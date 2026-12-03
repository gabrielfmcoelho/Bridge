package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

var (
	extScanEnvFile string
	extScanFile    string
	extScanDryRun  bool
	extScanServer  string
)

// dnsExternalScanCmd is the outside half of the DNS scan. Bridge's server
// resolves names from inside the network, so the public answer has to come
// from a machine off the VPN: this one.
var dnsExternalScanCmd = &cobra.Command{
	Use:   "dns-external-scan",
	Short: "Resolve Bridge's DNS records from this machine (off the VPN) and post the answers",
	Long: `Lists the DNS records of a Bridge instance, resolves each name with this
machine's resolver and posts the answers to POST /api/dns/external-scan.

Run it OFF the VPN: on it the names resolve to internal addresses, and the
command refuses to post. The instance and the token (editor or admin) come
from an env file with BRIDGE_URL and BRIDGE_TOKEN.

--resolver asks one DNS server (1.1.1.1) instead of this machine's resolver:
use it when the connection's own DNS times out on names with no address.

--file posts a payload prepared elsewhere ({"items":[{"domain","target"}]})
instead of resolving.`,
	Args: cobra.NoArgs,
	// A refused post or a VPN answer is not a usage mistake.
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		env, err := godotenv.Read(extScanEnvFile)
		if err != nil {
			return fmt.Errorf("reading %s: %w", extScanEnvFile, err)
		}
		base, token := strings.TrimRight(env["BRIDGE_URL"], "/"), env["BRIDGE_TOKEN"]
		if base == "" || token == "" {
			return fmt.Errorf("%s needs BRIDGE_URL and BRIDGE_TOKEN", extScanEnvFile)
		}
		// Each call to Bridge has its own minute; the lookups have theirs, so
		// a slow resolver can't eat the time left to post.
		call := func(method, path string, in, out any) error {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			return bridgeJSON(ctx, method, base+path, token, in, out)
		}

		var payload struct {
			Items []service.ExternalScanItem `json:"items"`
		}
		if extScanFile != "" {
			raw, err := os.ReadFile(extScanFile)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				return fmt.Errorf("%s: %w", extScanFile, err)
			}
		} else {
			var list struct {
				Data []struct {
					Domain string `json:"domain"`
				} `json:"data"`
			}
			if err := call(http.MethodGet, "/api/dns", nil, &list); err != nil {
				return err
			}
			domains := make([]string, len(list.Data))
			for i, d := range list.Data {
				domains[i] = d.Domain
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			fmt.Fprintf(os.Stderr, "resolving %d names (a failing lookup takes up to 20 s)\n", len(domains))
			done := 0
			var unresolved []string
			payload.Items, unresolved = service.ExternalTargets(ctx, domains, extScanServer, func(domain, target string, ok bool) {
				done++
				switch {
				case !ok:
					target = "lookup failed, left as it was"
				case target == "":
					target = "not public"
				}
				fmt.Fprintf(os.Stderr, "[%3d/%d] %s -> %s\n", done, len(domains), domain, target)
			})
			if len(unresolved) > 0 {
				sort.Strings(unresolved)
				fmt.Fprintf(os.Stderr, "note: %d name(s) could not be looked up (resolver error) and are left as they were: %s\n", len(unresolved), strings.Join(unresolved, ", "))
			}
			if len(payload.Items) == 0 {
				return fmt.Errorf("no name could be looked up: check this machine's connection and run again")
			}
		}
		sort.Slice(payload.Items, func(i, j int) bool { return payload.Items[i].Domain < payload.Items[j].Domain })

		// shortcut: a quarter separates the two cases seen at SEAD — off the
		// VPN a stray public name points at a private address (1 of 186), on
		// it most names do (108 of 186). Revisit if a run lands in between.
		if internal := service.InternalAnswers(payload.Items); len(internal)*4 > len(payload.Items) {
			return fmt.Errorf("%d of %d names answered a private address (e.g. %s): this is the internal view — disconnect the VPN and run again",
				len(internal), len(payload.Items), internal[0])
		} else if len(internal) > 0 {
			fmt.Fprintf(os.Stderr, "note: %d public name(s) answer a private address, recorded as is: %s\n", len(internal), strings.Join(internal, ", "))
		}
		if extScanDryRun {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", " ")
			return enc.Encode(payload)
		}
		var sum service.ExternalScanSummary
		if err := call(http.MethodPost, "/api/dns/external-scan", payload, &sum); err != nil {
			return err
		}
		byTarget := map[string]int{}
		for _, it := range payload.Items {
			byTarget[it.Target]++
		}
		targets := make([]string, 0, len(byTarget))
		for t := range byTarget {
			targets = append(targets, t)
		}
		sort.Slice(targets, func(i, j int) bool { return byTarget[targets[i]] > byTarget[targets[j]] })
		fmt.Printf("%d records updated, %d names sent\n", sum.Updated, len(payload.Items))
		for _, t := range targets {
			name := t
			if name == "" {
				name = "(not public)"
			}
			fmt.Printf("%5d  %s\n", byTarget[t], name)
		}
		if len(sum.Unknown) > 0 {
			fmt.Printf("no record for: %s\n", strings.Join(sum.Unknown, ", "))
		}
		return nil
	},
}

// bridgeJSON is one authenticated JSON call to a Bridge instance.
func bridgeJSON(ctx context.Context, method, url, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: %s: %s", method, url, resp.Status, strings.TrimSpace(string(raw)))
	}
	return json.Unmarshal(raw, out)
}

func init() {
	dnsExternalScanCmd.Flags().StringVar(&extScanEnvFile, "env-file", filepath.Join(homeDir(), ".config", "bridge", "sead.env"), "file with BRIDGE_URL and BRIDGE_TOKEN")
	dnsExternalScanCmd.Flags().StringVar(&extScanFile, "file", "", "post this payload instead of resolving")
	dnsExternalScanCmd.Flags().BoolVar(&extScanDryRun, "dry-run", false, "print the payload, post nothing")
	dnsExternalScanCmd.Flags().StringVar(&extScanServer, "resolver", "", "DNS server to ask (an address, e.g. 1.1.1.1) instead of this machine's resolver")
	rootCmd.AddCommand(dnsExternalScanCmd)
}
