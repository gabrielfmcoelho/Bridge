package cmd

import (
	// The daily routine's timezone is an IANA name; minimal images ship no zoneinfo.
	_ "time/tzdata"

	"context"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/api"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/httpx"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
	"github.com/spf13/cobra"
)

var (
	webPort int
	webOpen bool
)

var webCmd = &cobra.Command{
	Use:   "web",
	Short: "Start the web UI and API server",
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := database.Open(sshcmConfigDir())
		if err != nil {
			return fmt.Errorf("opening database: %w", err)
		}
		defer db.Close()

		// Root context cancelled on SIGINT/SIGTERM — drives graceful shutdown of
		// the HTTP server and the janitor below.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()

		// Host credentials (ssh_keys) → vault, and derived columns for older
		// secrets. Idempotent; runs before the env-gated consolidation below.
		vault.RunSSHKeyMigration(ctx, db)

		// Secrets in the command lines of older scans → vault, rows rewritten
		// redacted. Once (settings flag); before the server starts, so no scan
		// running alongside can see an older value win over its own.
		service.RunScanSecretsBackfill(ctx, db)

		// Env-gated one-shot: consolidate duplicate host passwords into shared
		// credentials when MIGRATE_SHARED_HOST_PASSWORDS=1 (idempotent, safe to
		// leave on). Runs after migrations so host_remote_users.secret_id exists.
		if err := vault.RunSharedHostPasswordMigrationIfEnabled(ctx, db); err != nil {
			return err
		}
		// Phase 2 (env-gated): soft-delete per-host password rows made redundant
		// by consolidation. Safe only because resolution above is link-first.
		if err := vault.RunSharedHostPasswordCleanupIfEnabled(ctx, db); err != nil {
			return err
		}

		// Classify scan-owned services that predate services.service_kind
		// (idempotent; a failure only leaves them unclassified).
		if n, err := store.NewServiceRepo(db.SQL).BackfillKinds(ctx); err != nil {
			log.Printf("[services] backfill service_kind: %v", err)
		} else if n > 0 {
			log.Printf("[services] classified %d service(s) by kind", n)
		}

		// Bridge's own entry in its API catalogue (Keycloak-managed keys).
		if err := api.SeedBridgeCatalog(ctx, db); err != nil {
			log.Printf("[atlas] seed bridge catalogue entry: %v", err)
		}

		// OS update runs the last shutdown cut short can't resume (their
		// goroutines are gone): close them as interrupted.
		if err := store.NewOSUpdateRepo(db.SQL).MarkInterrupted(ctx); err != nil {
			log.Printf("[osupdate] mark interrupted runs: %v", err)
		}

		// Background: clean up expired share links every hour (Phase 3 Task 3.4),
		// and purge the files links received once past their retention.
		// Stops when ctx is cancelled (shutdown signal).
		vault.NewShareLinkJanitor(db.SQL).WithFiles(api.ShareFileStore(db)).Start(ctx)
		// Background: write API token usage counts every minute.
		auth.StartTokenUsageFlusher(ctx, db.SQL)
		// Background: the daily DNS and host scans, when an admin turned them on.
		api.StartRoutines(ctx, db, configPath)

		apiRouter := api.NewRouter(db, configPath)

		mux := http.NewServeMux()

		// API routes, and the API reference (ReDoc) at /docs
		mux.Handle("/api/", apiRouter)
		mux.Handle("/docs", apiRouter)
		mux.Handle("/docs/", apiRouter)

		// Serve embedded static frontend (Next.js export) at /
		staticFS, err := fs.Sub(staticFS, "static")
		if err != nil {
			// No static directory embedded yet — serve a placeholder.
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					return
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, `<!DOCTYPE html><html><body style="background:#111;color:#eee;font-family:sans-serif;display:flex;align-items:center;justify-content:center;height:100vh">
					<div style="text-align:center"><h1>SSHCM API</h1><p>Frontend not built yet. Run <code>make build-frontend</code> first.</p>
					<p style="margin-top:1em">API available at <a href="/api/auth/status" style="color:#60a5fa">/api/auth/status</a></p></div></body></html>`)
			})
		} else {
			fileServer := http.FileServer(http.FS(staticFS))
			mux.Handle("/", fileServer)
		}

		addr := fmt.Sprintf(":%d", webPort)
		url := fmt.Sprintf("http://localhost:%d", webPort)

		if webOpen {
			go openBrowser(url)
		}

		fmt.Printf("Starting sshcm at %s\n", url)
		fmt.Println("Press Ctrl+C to stop")

		// http.Server with explicit timeouts. WriteTimeout intentionally
		// left unset because long-running SSH operations (TestCapture
		// runs many sequential commands) can legitimately exceed any
		// fixed deadline. ReadHeaderTimeout caps slowloris-style stalls;
		// IdleTimeout closes leaking keep-alive sockets.
		srv := &http.Server{
			Addr:              addr,
			Handler:           mux,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", addr, err)
		}
		// Serve until SIGINT/SIGTERM, then drain in-flight requests (15s budget).
		if err := httpx.GracefulServe(ctx, srv, ln, 15*time.Second); err != nil {
			return err
		}
		fmt.Println("\nShut down cleanly")
		return nil
	},
}

func init() {
	webCmd.Flags().IntVar(&webPort, "port", 8080, "port to listen on")
	webCmd.Flags().BoolVar(&webOpen, "open", false, "open browser automatically")
	rootCmd.AddCommand(webCmd)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	}
	if cmd != nil {
		cmd.Start()
	}
}
