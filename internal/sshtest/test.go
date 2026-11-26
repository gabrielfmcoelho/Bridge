package sshtest

import (
	"encoding/base64"
	"fmt"
	"log"
	"maps"
	"net"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Auth represents an SSH authentication method — either password or in-memory
// private key. Use PasswordAuth or KeyAuth to construct one.
type Auth struct {
	method string // "password" or "key"
	password string
	keyPEM   []byte
}

// Method returns "password" or "key".
func (a Auth) Method() string { return a.method }

// Password returns the stored password (available for both auth types when the
// host has a saved password — needed for sudo operations even on key-auth hosts).
func (a Auth) Password() string { return a.password }

// PasswordAuth creates an Auth that connects with password.
func PasswordAuth(password string) Auth {
	return Auth{method: "password", password: password}
}

// KeyAuth creates an Auth that connects with a private key. The password is
// still carried for sudo operations on the remote host.
func KeyAuth(keyPEM []byte, sudoPassword string) Auth {
	return Auth{method: "key", keyPEM: keyPEM, password: sudoPassword}
}

// HostKey is how Dial checks the server's SSH host key.
type HostKey struct {
	Check ssh.HostKeyCallback
	// Algorithms offered for the host key (the pinned key's, so the server
	// shows that key); nil = x/crypto's default order.
	Algorithms []string
}

// Dial opens an SSH connection using the provided auth method, checking the
// server's host key with hostKey (service.HostKeyCheck builds it).
func Dial(hostname, port, user string, auth Auth, hostKey HostKey) (*ssh.Client, error) {
	if port == "" {
		port = "22"
	}

	var methods []ssh.AuthMethod
	switch auth.method {
	case "key":
		if len(auth.keyPEM) == 0 {
			return nil, fmt.Errorf("no private key bytes provided")
		}
		signer, err := ssh.ParsePrivateKey(auth.keyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse private key: %w", err)
		}
		methods = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	default:
		methods = []ssh.AuthMethod{ssh.Password(auth.password)}
	}

	config := &ssh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback:   hostKey.Check,
		HostKeyAlgorithms: hostKey.Algorithms,
		Timeout:           10 * time.Second,
	}
	return ssh.Dial("tcp", net.JoinHostPort(hostname, port), config)
}

const fixDevNullCmd = `sudo -n sh -c 'if [ ! -e /dev/null ] || [ ! -c /dev/null ] || [ "$(stat -c "%a" /dev/null 2>/dev/null)" != "666" ] || [ "$(stat -c "%u:%g" /dev/null 2>/dev/null)" != "0:0" ]; then rm -f /dev/null && mknod -m 666 /dev/null c 1 3 && chown root:root /dev/null; fi'`

// VMInfo contains captured info from a remote machine.
type VMInfo struct {
	CPU            string   `json:"cpu"`
	CPUUsage       string   `json:"cpu_usage"`
	RAM            string   `json:"ram"`
	RAMUsed        string   `json:"ram_used"`
	RAMPercent     string   `json:"ram_percent"`
	Storage        string   `json:"storage"`
	StorageUsed    string   `json:"storage_used"`
	DiskPercent    string   `json:"disk_percent"`
	OS             string   `json:"os"`
	Kernel         string   `json:"kernel"`
	Arch           string   `json:"arch,omitempty"`
	// RebootRequired: /var/run/reboot-required (deb) or needs-restarting -r (rpm).
	RebootRequired bool `json:"reboot_required,omitempty"`
	Uptime         string   `json:"uptime"`
	LastLogins     []string `json:"last_logins"`
	Services       []string `json:"services"`
	ServiceDetails []string `json:"service_details"`
	Containers     []string `json:"containers"`
	ContainerStats []string `json:"container_stats"`
	Ports          []string `json:"ports"`
	PublicIP       string   `json:"public_ip"`
	Hostname       string   `json:"hostname_remote"`
	Users          string   `json:"logged_users"`
	LoadAvg        string   `json:"load_avg"`
	SwapTotal      string   `json:"swap_total"`
	SwapUsed       string   `json:"swap_used"`
	ParsedContainers  []ContainerInfo    `json:"parsed_containers,omitempty"`
	// ContainersKnown reports that `docker ps` actually answered — false when
	// docker was unreadable (no passwordless sudo, dead daemon, timeout), where
	// an empty ParsedContainers means "we couldn't look", not "nothing runs
	// here". Service reconciliation needs the distinction before it marks
	// container services offline. Docker simply not being installed counts as
	// known-empty.
	ContainersKnown   bool               `json:"containers_known"`
	// SudoNoPasswd: the login user reaches root with no password
	// (noPasswdProbeCmd). Kept on the host (hosts.sudo_nopasswd), where it lets
	// root operations run on a host with no stored password.
	SudoNoPasswd bool `json:"sudo_nopasswd"`
	Warnings          []string           `json:"warnings,omitempty"`
	ProcessDetails    []ProcessDetail    `json:"process_details,omitempty"`
	SSHKeys           []SSHKeyInfo       `json:"ssh_keys,omitempty"`
	SystemdServices   []SystemdService   `json:"systemd_services,omitempty"`
	InstalledPackages []InstalledPackage  `json:"installed_packages,omitempty"`
	CronJobs          []string           `json:"cron_jobs,omitempty"`
	Cron              *CronInfo          `json:"cron,omitempty"`
	// SecretsRedacted: service.RecordScanSecrets ran on this scan, so its
	// command lines hold only tokens; the startup backfill skips it.
	SecretsRedacted   bool               `json:"secrets_redacted,omitempty"`
	Agents            []Agent            `json:"agents,omitempty"`
	ServiceInventory  []DiscoveredService `json:"service_inventory,omitempty"`
	ResourceTop       *ResourceUsageSnapshot `json:"resource_top,omitempty"`
	Profile           *HostProfile       `json:"profile,omitempty"`
	FirewallStatus    string             `json:"firewall_status,omitempty"`
	RemoteUsers       []RemoteUserInfo   `json:"remote_users,omitempty"`
	PortOwners        []PortOwner        `json:"port_owners,omitempty"`
	// Filesystems, Disks, VolumeGroups: every partition, raw disk and LVM
	// group (storage.go). Storage / StorageUsed sum the local filesystems and
	// DiskPercent is the fullest one (DiskFullest), falling back to df / alone.
	Filesystems  []Filesystem  `json:"filesystems,omitempty"`
	Disks        []BlockDisk   `json:"disks,omitempty"`
	VolumeGroups []VolumeGroup `json:"volume_groups,omitempty"`
	DiskFullest  string        `json:"disk_fullest,omitempty"`
	// WebServers: nginx / Apache / php-fpm on the host and in running
	// containers, with their sites (webservers.go).
	WebServers []WebServer `json:"web_servers,omitempty"`
	// GitRemotes: remotes of the git checkouts on the host and in running
	// containers (gitremotes.go). nil = the probe didn't run, [] = none.
	// GitRemotesPartial: a part stopped early, so the list may miss repos.
	GitRemotes        []GitRemote `json:"git_remotes"`
	GitRemotesPartial bool        `json:"git_remotes_partial,omitempty"`
	// ReleaseRisks: what a release upgrade would trip over, with its
	// warnings (releaserisk.go). nil = the probe didn't run.
	ReleaseRisks *ReleaseRisks `json:"release_risks"`
	// CredHits: config-file credentials captured by the credsources probe
	// (credsources.go). Transient — each holds plaintext, never serialized;
	// service.RecordScanSecrets vaults them and builds CredentialSources.
	CredHits []CredHit `json:"-"`
	// CredSourcesScanned marks that the credsources probe ran (root, in a job
	// scan), so an empty CredentialSources means "found none", not "didn't run".
	CredSourcesScanned bool `json:"-"`
	// CredentialSources: provenance of the captured config-file credentials —
	// tokens and field names only, never a value (credsources.go). nil = the
	// probe didn't run; service.RecordScanSecrets fills the tokens.
	CredentialSources []CredentialSource `json:"credential_sources"`
	// Dependencies is the host's and each container's OS, runtimes and
	// packages (deps.go). Kept out of the stored scan JSON: the scan handler
	// writes it to dependency_inventory; container package lists would
	// bloat host_scans.
	Dependencies []DepScope `json:"-"`
	SSHAuthPolicy     *SSHAuthPolicy     `json:"ssh_auth_policy,omitempty"`
	// DeepFacts: heavier, non-secret enrichment (outbound flows, patch
	// freshness; deepfacts.go). Populated only in CaptureJob, nil in
	// CaptureSync — "the probe didn't run", like GitRemotes.
	DeepFacts *DeepFacts `json:"deep_facts,omitempty"`
	// DBMeta: MySQL/MariaDB metadata read as root (schemas, accounts, exposure;
	// dbmeta.go). Only metadata — never a value. Populated only in CaptureJob
	// with a stored password; nil = the probe didn't run. service.RecordScanDatabases
	// turns its schemas into Atlas database rows.
	DBMeta *DBMeta `json:"db_meta,omitempty"`
}

// SSHAuthPolicy summarizes the SSH server's authentication policy as observed
// by `sshd -T` (with fallback to /etc/ssh/sshd_config). Operators use this to
// answer "does this host accept password logins, and for which users?".
//
// Fields mirror the canonical sshd_config directives (lowercased, since
// `sshd -T` always emits keys in lowercase). Empty strings mean the directive
// could not be determined (typically because we lacked permission to run
// `sshd -T` and the config file wasn't parseable either).
type SSHAuthPolicy struct {
	PasswordAuth          string   `json:"password_auth,omitempty"`           // "yes" | "no"
	KbdInteractiveAuth    string   `json:"kbd_interactive_auth,omitempty"`    // "yes" | "no"
	UsePAM                string   `json:"use_pam,omitempty"`                 // "yes" | "no"
	PermitRootLogin       string   `json:"permit_root_login,omitempty"`       // "yes" | "no" | "prohibit-password" | "forced-commands-only"
	PubkeyAuth            string   `json:"pubkey_auth,omitempty"`             // "yes" | "no"
	AuthenticationMethods string   `json:"authentication_methods,omitempty"`  // e.g. "publickey,password" or "any"
	AllowUsers            []string `json:"allow_users,omitempty"`
	AllowGroups           []string `json:"allow_groups,omitempty"`
	DenyUsers             []string `json:"deny_users,omitempty"`
	DenyGroups            []string `json:"deny_groups,omitempty"`
	Source                string   `json:"source,omitempty"` // "sshd -T" | "sshd -T (sudo)" | "sshd_config" | ""
	// DirectiveSources maps a lowercased directive name to a list of
	// "<file>:<line>" hits found in /etc/ssh/sshd_config and its drop-in
	// fragments. Useful to answer "which file is setting PasswordAuth=no?"
	// when the daemon's effective config came from somewhere unexpected
	// (cloud-init drop-in, vendor hardening preset, etc.).
	DirectiveSources map[string][]DirectiveSource `json:"directive_sources,omitempty"`
}

// DirectiveSource records a single occurrence of an sshd_config directive,
// including the surrounding line text so the UI can show what value is
// being set without re-fetching the file.
type DirectiveSource struct {
	File  string `json:"file"`
	Line  int    `json:"line"`
	Value string `json:"value,omitempty"` // raw line content with the directive value (no key prefix)
}

// PortOwner attaches ownership info to a listening port so the UI can tell
// operators which application actually answers on each port (docker
// container, nginx server_name, systemd service, or bare process).
type PortOwner struct {
	Port      int    `json:"port"`
	Process   string `json:"process,omitempty"`    // raw name from ss (docker-proxy, nginx, sshd, …)
	OwnerType string `json:"owner_type,omitempty"` // "container" | "nginx" | "process" | "docker"
	OwnerName string `json:"owner_name,omitempty"` // container name, "nginx", or process name
	Target    string `json:"target,omitempty"`     // container image or nginx server_name(s)
}

// RemoteUserInfo describes a real (non-system) user account discovered on the
// remote host. The scan persists these so the "delete remote user" wizard can
// offer a dropdown instead of asking the operator to type the name manually.
type RemoteUserInfo struct {
	Name      string `json:"name"`
	UID       int    `json:"uid"`
	Shell     string `json:"shell,omitempty"`
	Home      string `json:"home,omitempty"`
	HasLogin  bool   `json:"has_login"`
	IsCurrent bool   `json:"is_current,omitempty"`
	// PasswordStatus is parsed from `passwd -S <user>` field 2:
	//   "P"   = a usable password is set
	//   "L"   = the account is locked (`!` prefix in /etc/shadow)
	//   "NP"  = no password is set (empty shadow field)
	//   ""    = unknown (passwd -S unavailable / not run with privileges)
	// Cross-reference with SSHAuthPolicy.PasswordAuth to know whether this
	// user can actually log in via password.
	PasswordStatus string `json:"password_status,omitempty"`
	// LastLogins holds up to 5 most-recent SSH logins for this user,
	// extracted server-side from `last`'s output. Populated AFTER the
	// account list (Session 7) finishes so we can attach logins only to
	// recognized real users. Bookkeeping rows (reboot, shutdown, wtmp,
	// runlevel) are filtered before grouping.
	LastLogins []LoginEntry `json:"last_logins,omitempty"`
}

// LoginEntry is one parsed row from `last`. From is the source host
// (column 3 of `last`'s tabular output); When carries the date+time
// fragment plus any trailing markers like "still logged in" or
// "(00:26)" so the frontend can render the same context the operator
// would see at a terminal.
type LoginEntry struct {
	From string `json:"from"`
	When string `json:"when"`
}

// ContainerInfo holds structured data about a running Docker container.
type ContainerInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Status string `json:"status"`
	Ports  string `json:"ports"`
}

// SSHKeyInfo holds info about an SSH key found on the remote host during scan.
type SSHKeyInfo struct {
	User        string `json:"user,omitempty"` // owning account (empty on legacy scans that only read login user)
	Name        string `json:"name"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Source      string `json:"source"` // "authorized_keys" or "private_key"
	Managed     bool   `json:"managed,omitempty"`
	ManagedName string `json:"managed_name,omitempty"`
}

// SystemdService holds info about a running systemd unit.
type SystemdService struct {
	Unit        string `json:"unit"`
	Description string `json:"description,omitempty"`
	IsNative    bool   `json:"is_native"`
}

// CronJob represents one scheduled task discovered on the host. The Source
// field disambiguates origin: "system" (/etc/crontab), "/etc/cron.d/<file>",
// "/etc/cron.<period>" (drop-in directories), "user:<name>" (per-user
// crontab in /var/spool/cron/), "anacron", or "timer" (systemd .timer unit).
type CronJob struct {
	Source   string `json:"source"`
	Kind     string `json:"kind"` // "cron" | "anacron" | "timer"
	Schedule string `json:"schedule"`
	User     string `json:"user,omitempty"`
	Command  string `json:"command"`
	NextRun  string `json:"next_run,omitempty"`
	LastRun  string `json:"last_run,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	// MissingBinary: the command's absolute binary path is not executable on the host.
	MissingBinary bool `json:"missing_binary,omitempty"`
}

// CronInfo bundles cron daemon state and every scheduled task on the host
// (cron + anacron + systemd timers, normalized into a single Jobs slice).
// Replaces the prior raw-string CronJobs field for richer UI rendering.
// CronJobs is still populated alongside this for backward compatibility
// with older frontends and persisted scan records.
type CronInfo struct {
	DaemonInstalled bool      `json:"daemon_installed"`
	DaemonActive    bool      `json:"daemon_active"`
	DaemonEnabled   bool      `json:"daemon_enabled"`
	DaemonName      string    `json:"daemon_name,omitempty"`
	Jobs            []CronJob `json:"jobs,omitempty"`
}

// DiscoveredService represents one application service (web server,
// database, cache, queue, mail server, …) detected on the host. The Sources
// field records which signals fired during detection so the UI can show
// e.g. "nginx: managed by systemd, listening on :80, version 1.24" as a
// single row instead of duplicating the entry across the Systemd Services
// and Running Services panels (which is what the prior split UI did).
//
// DiscoveredService and Agent are deliberately disjoint catalogs —
// monitoring/security/EDR/cloud agents go in Agent; application servers
// go here. captureServices skips any service whose canonical name has
// already been classified as an agent so we never double-count.
type DiscoveredService struct {
	Name           string   `json:"name"`     // canonical key (e.g. "nginx", "postgresql")
	Label          string   `json:"label"`    // display name
	Kind           string   `json:"kind"`     // web|proxy|database|cache|queue|dns|mail|file-sharing|directory|runtime|analytics|logging
	Vendor         string   `json:"vendor,omitempty"`
	State          string   `json:"state,omitempty"`   // active|inactive|failed|running|stopped
	Enabled        bool     `json:"enabled,omitempty"` // boot persistence
	Unit           string   `json:"unit,omitempty"`
	Instance       string   `json:"instance,omitempty"` // app-server instance: unit or install dir
	Apps           []string `json:"apps,omitempty"`     // applications deployed on it
	PID            int      `json:"pid,omitempty"`
	Version        string   `json:"version,omitempty"` // package version when known
	Package        string   `json:"package,omitempty"`
	Ports          []int    `json:"ports,omitempty"`
	ContainerID    string   `json:"container_id,omitempty"`
	ContainerImage string   `json:"container_image,omitempty"`
	Sources        []string `json:"sources,omitempty"` // ["systemd","process","package","port","container"]
	// HostRunning reports a live instance running on the host itself — an
	// active systemd unit, a process outside every container cgroup, or a
	// listener no container published. A host with both a native postgres and
	// a postgres container reports HostRunning plus a ContainerID; a
	// container-only host reports the ContainerID alone.
	HostRunning bool `json:"host_running,omitempty"`
	// HostPorts is the subset of Ports owned by the host instance (Ports also
	// carries the ports a container published, which the UI still shows).
	HostPorts []int `json:"host_ports,omitempty"`
}

// Agent represents a detected management/monitoring/security agent on the
// host. Detection cross-references several signals (systemd unit files,
// installed packages, running processes, listening ports) and records which
// signals fired so the UI can show "this agent is installed but stopped"
// distinctly from "this agent is actively running".
type Agent struct {
	Name       string   `json:"name"`              // catalog key (e.g. "zabbix-agent2")
	Label      string   `json:"label"`             // display name
	Vendor     string   `json:"vendor,omitempty"`
	Category   string   `json:"category"`          // monitoring|logging|security|inventory|config-mgmt|backup|cloud|orchestration|remote-access
	State      string   `json:"state,omitempty"`   // active|inactive|failed|running|stopped|""
	Enabled    bool     `json:"enabled,omitempty"` // boot persistence (systemd is-enabled)
	Unit       string   `json:"unit,omitempty"`    // matched systemd unit
	PID        int      `json:"pid,omitempty"`
	Version    string   `json:"version,omitempty"` // package version when known
	Package    string   `json:"package,omitempty"`
	Ports      []int    `json:"ports,omitempty"`
	ConfigPath string   `json:"config_path,omitempty"` // documentation: standard config path for this agent
	Sources    []string `json:"sources,omitempty"`     // ["systemd","process","package","port"]
}

// InstalledPackage holds info about a key package found on the host.
type InstalledPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"` // "apt", "rpm"
}

// ProcessDetail holds detailed info about an unidentified/interesting process.
type ProcessDetail struct {
	PID     string `json:"pid"`
	User    string `json:"user"`
	CPU     string `json:"cpu"`
	MEM     string `json:"mem"`
	Command string `json:"command"`
	CWD     string `json:"cwd"`
	StartedVia string `json:"started_via"` // systemd, cron, manual, unknown
	Venv    string `json:"venv,omitempty"`
	Ports   string `json:"ports,omitempty"`
	Unit    string `json:"unit,omitempty"` // systemd service from the cgroup
	// InContainer: the cgroup puts the process in a container. Read in the
	// process-details run itself, so as root when it is (a hidepid host hides
	// other users' cgroups from the unprivileged sweep).
	InContainer bool `json:"-"`
}

// Test runs a simple "echo OK" over SSH to verify connectivity.
func Test(client *ssh.Client) error {
	session, err := newSession(client)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	defer session.Close()
	if _, err := session.CombinedOutput("echo OK"); err != nil {
		return fmt.Errorf("run test command: %w", err)
	}
	return nil
}

// TestCapture tests SSH connectivity and captures VM info. sudoPassword is
// optional: when non-empty the SSH-key scan can read foreign users' homes
// via `sudo -S`, which matters after create-remote-user because the login
// user typically doesn't have NOPASSWD sudo.
//
// Panics inside captureVMInfo (parser bugs, slice out-of-bounds on weird
// `last`/`ps` output, …) are caught here and converted into a normal
// error return with the panic value + stack snippet, so the HTTP handler
// can surface a real message instead of letting net/http close the
// connection mid-response (which the proxy logs as "socket hang up").
//
// mode picks the time budgets: CaptureSync fits the browser's 120 s request,
// CaptureJob (a background run) gives the probes more time.
func TestCapture(client *ssh.Client, sudoPassword string, mode CaptureMode) (info *VMInfo, retErr error) {
	defer enterMode(client, mode)()
	defer trackScan(client)()
	defer func() {
		if rv := recover(); rv != nil {
			log.Printf("[sshscan] panic during capture: %v\n%s", rv, debug.Stack())
			info = nil
			retErr = fmt.Errorf("scan capture panicked: %v", rv)
		}
	}()
	return captureVMInfo(client, sudoPassword)
}

// FixDevNull attempts to repair /dev/null permissions on the remote host.
func FixDevNull(client *ssh.Client) (string, error) {
	return fixDevNull(client)
}

// sshCmdTimeout caps how long a single remote command can run before we
// give up and force-close the session. Most healthy commands return in
// under a second; anything above this is almost certainly a hang
// (df on a stuck NFS mount, curl waiting on dead DNS, etc).
const sshCmdTimeout = 30 * time.Second

// CaptureMode picks a capture's time budgets.
type CaptureMode int

const (
	// CaptureSync fits the synchronous scan, inside the browser's 120 s request.
	CaptureSync CaptureMode = iota
	// CaptureJob is a background scan: the deadlines that exist only for
	// that request are raised. Caps on output size stay.
	CaptureJob
)

// budget is what a capture may spend: each plain command (runCmd), the
// unprivileged git probe's whole session, its host walk and the time within
// which a container's walk may still start (seconds).
type budget struct {
	cmd, gitProbe    time.Duration
	gitWalk, gitCtrs int
}

var budgets = map[CaptureMode]budget{
	CaptureSync: {cmd: sshCmdTimeout, gitProbe: gitProbeTimeout, gitWalk: 20, gitCtrs: gitCtrBudget},
	CaptureJob:  {cmd: 2 * time.Minute, gitProbe: 9 * time.Minute, gitWalk: 180, gitCtrs: 300},
}

// jobClients are the clients a CaptureJob capture is running on. The budget
// is looked up by client so the ~40 runCmd callers keep their signature.
var jobClients sync.Map

// enterMode puts client on mode's budget until the returned func is called.
func enterMode(client *ssh.Client, mode CaptureMode) func() {
	if mode != CaptureJob {
		return func() {}
	}
	jobClients.Store(client, true)
	return func() { jobClients.Delete(client) }
}

// budgetOf is client's budget: the job one inside a CaptureJob capture.
func budgetOf(client *ssh.Client) budget {
	if _, ok := jobClients.Load(client); ok {
		return budgets[CaptureJob]
	}
	return budgets[CaptureSync]
}

// jobMode reports whether client is inside a CaptureJob capture — the gate for
// heavy probes (the config-file secret probe) that stay null in the 120 s
// synchronous scan.
func jobMode(client *ssh.Client) bool {
	_, ok := jobClients.Load(client)
	return ok
}

// runCmdWithDeadline executes cmd in a fresh session with a hard deadline.
// On timeout it closes the session (which makes the underlying
// CombinedOutput return on its goroutine) and logs the offending command
// snippet so operators can identify chronic offenders. Returns the
// captured output (possibly partial on timeout) and an error if the
// session failed or the deadline fired.
func runCmdWithDeadline(client *ssh.Client, cmd string, timeout time.Duration) (string, error) {
	session, err := newSession(client)
	if err != nil {
		return "", fmt.Errorf("new session: %w", err)
	}

	type result struct {
		out []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, runErr := session.CombinedOutput(cmd)
		ch <- result{out, runErr}
	}()

	select {
	case r := <-ch:
		session.Close()
		return string(r.out), r.err
	case <-time.After(timeout):
		// Force-close the session — the goroutine's CombinedOutput will
		// return with an error and write to the buffered channel; we
		// don't need to read it (Go GC will collect the goroutine).
		session.Close()
		snippet := cmd
		if len(snippet) > 120 {
			snippet = snippet[:120] + "..."
		}
		log.Printf("[sshcmd] timeout after %s: %q", timeout, snippet)
		if st := stateOf(client); st != nil {
			st.timedOut.Add(1)
		}
		return "", fmt.Errorf("ssh cmd timeout after %s", timeout)
	}
}

func runCmd(client *ssh.Client, cmd string) string {
	out, err := runCmdWithDeadline(client, cmd, budgetOf(client).cmd)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cleanCommandOutput(out, nil))
}

func runCmdWithWarnings(client *ssh.Client, cmd string, warnings map[string]bool) string {
	out, err := runCmdWithDeadline(client, cmd, budgetOf(client).cmd)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cleanCommandOutput(out, warnings))
}

func runCmdRaw(client *ssh.Client, cmd string) (string, error) {
	out, execErr := runCmdWithDeadline(client, cmd, budgetOf(client).cmd)
	cleaned := strings.TrimSpace(cleanCommandOutput(out, nil))
	if execErr != nil {
		if cleaned == "" {
			return "", execErr
		}
		return cleaned, fmt.Errorf("%s: %w", cleaned, execErr)
	}
	return cleaned, nil
}

// RunPrivilegedScript executes an arbitrary shell script under sudo on the
// remote host. It is the exported cousin of runSudoCmd, intended for operations
// like Grafana Agent install that need root + full shell features. The script
// is base64-encoded before transport so no outer-shell metacharacters leak.
func RunPrivilegedScript(client *ssh.Client, password, script string) (string, error) {
	return runSudoCmd(client, password, script)
}

// RunScript executes an arbitrary shell script as the SSH user, with the same
// base64 transport as RunPrivilegedScript. No deadline: the caller bounds it
// (closing the client ends the session).
func RunScript(client *ssh.Client, script string) (string, error) {
	session, err := newSession(client)
	if err != nil {
		return "", err
	}
	defer session.Close()
	encoded := base64.StdEncoding.EncodeToString([]byte(script))
	out, execErr := session.CombinedOutput(fmt.Sprintf("sh -c 'echo %s | base64 -d | sh' 2>&1", encoded))
	cleaned := strings.TrimSpace(cleanCommandOutput(string(out), nil))
	if execErr != nil {
		if cleaned == "" {
			return "", execErr
		}
		return cleaned, fmt.Errorf("%s: %w", cleaned, execErr)
	}
	return cleaned, nil
}

// runSudoCmd executes a command under sudo on the remote host, feeding the
// password via the session's stdin pipe. This avoids interpolating the password
// into the command string (which would expose it in /proc/*/cmdline and break
// on passwords containing shell metacharacters like single quotes).
//
// Returns immediately with an error when password is empty: sudo would
// otherwise read an empty stdin, log "no password was provided", and
// burn ~3 seconds on PAM's faildelay before failing. Callers that can
// tolerate degraded data (key-enum, cron user crontabs, passwd -Sa,
// sshd -T) are responsible for falling back to unprivileged paths.
func runSudoCmd(client *ssh.Client, password, cmd string) (string, error) {
	if password == "" {
		return "", fmt.Errorf("sudo password not available")
	}
	session, err := newSession(client)
	if err != nil {
		return "", err
	}
	defer session.Close()

	// Base64-encode the script so no shell metacharacter (esp. `$var` or `$(…)`
	// inside awk/sh single-quoted regions) is interpreted by the outer login
	// shell before sudo dispatches it. Without this, a `%q` double-quoted
	// wrapper leaks outer-shell expansion into the script body and silently
	// empties every unset variable — e.g. `$1/$3/$6` inside an awk program.
	//
	// `-p ''` silences sudo's own password prompt. Otherwise `sudo -S` still
	// writes `[sudo] password for <user>: ` to stderr (no trailing newline);
	// with `2>&1` merging stderr into stdout, that prompt gets glued onto the
	// first real output line and corrupts it for line-oriented parsers.
	encoded := base64.StdEncoding.EncodeToString([]byte(cmd))
	fullCmd, feed := sudoInvocation(password, fmt.Sprintf("sh -c 'echo %s | base64 -d | sh' 2>&1", encoded))
	if feed {
		stdin, err := session.StdinPipe()
		if err != nil {
			return "", fmt.Errorf("stdin pipe: %w", err)
		}
		// Feed the password followed by a newline to sudo -S, then close stdin
		// so the wrapped command's own stdin is EOF (safe for non-interactive use).
		go func() {
			fmt.Fprintln(stdin, password)
			stdin.Close()
		}()
	}
	out, execErr := session.CombinedOutput(fullCmd)
	cleaned := strings.TrimSpace(cleanCommandOutput(string(out), nil))
	if execErr != nil {
		if cleaned == "" {
			return "", execErr
		}
		return cleaned, fmt.Errorf("%s: %w", cleaned, execErr)
	}
	return cleaned, nil
}


func fixDevNull(client *ssh.Client) (string, error) {
	before := runCmd(client, "ls -l /dev/null 2>&1")
	if before == "" {
		before = runCmd(client, "stat /dev/null 2>&1")
	}

	if _, err := runCmdRaw(client, fixDevNullCmd); err != nil {
		return before, fmt.Errorf("automatic fix requires sudo permission (NOPASSWD) on remote host: %w", err)
	}

	after := runCmd(client, "ls -l /dev/null 2>&1")
	verify := runCmd(client, `test -c /dev/null && [ "$(stat -c "%a" /dev/null 2>/dev/null)" = "666" ] && [ "$(stat -c "%u:%g" /dev/null 2>/dev/null)" = "0:0" ] && echo OK || echo FAIL`)
	if verify != "OK" {
		if after == "" {
			after = "validation failed after fix attempt"
		}
		return strings.TrimSpace(before + "\n" + after), fmt.Errorf("fix command executed but /dev/null is still not in expected state")
	}

	if after == "" {
		after = "-rw-rw-rw- root root /dev/null"
	}
	return strings.TrimSpace(before + "\n" + after), nil
}

// SetupSudoNopasswd configures passwordless sudo for user, who need not be
// the login user: connected as sead-manutencao it can configure coolify.
func SetupSudoNopasswd(client *ssh.Client, loginUser, user, password string) (string, error) {
	return setupSudoNopasswd(client, loginUser, user, password)
}

// nopasswdProbe is the command that prints OK when user reaches root with no
// password. The login user asks sudo itself; for anyone else the question
// has to be asked as that user, which only root can do (asRoot).
func nopasswdProbe(loginUser, user string) (cmd string, asRoot bool) {
	if user == loginUser {
		return `sudo -n true 2>/dev/null && echo OK || echo FAIL`, false
	}
	return fmt.Sprintf(`sudo -n -u %s sudo -n true 2>/dev/null && echo OK || echo FAIL`, user), true
}

func setupSudoNopasswd(client *ssh.Client, loginUser, user, password string) (string, error) {
	file := fmt.Sprintf("/etc/sudoers.d/%s-nopasswd", user)
	rule := fmt.Sprintf("%s ALL=(ALL) NOPASSWD:ALL", user)

	probe, asRoot := nopasswdProbe(loginUser, user)
	works := func() bool {
		var out string
		if asRoot {
			out, _ = runSudoCmd(client, password, probe)
		} else {
			out, _ = runCmdRaw(client, probe)
		}
		return strings.HasSuffix(strings.TrimSpace(out), "OK")
	}

	// A rule for a user that isn't there would be written and never work.
	if user != loginUser {
		out, err := runCmdRaw(client, fmt.Sprintf(`id -u %s >/dev/null 2>&1 && echo EXISTS || echo MISSING`, user))
		if err != nil {
			return out, fmt.Errorf("probe user %s: %w", user, err)
		}
		if strings.TrimSpace(out) != "EXISTS" {
			return fmt.Sprintf("User %s does not exist on the remote host.", user), ErrUserMissing
		}
	}

	if works() {
		return "NOPASSWD already configured for " + user, nil
	}

	// Write sudoers drop-in via stdin-piped sudo (password never in command string)
	script := fmt.Sprintf(
		`echo "%s" > %s && chmod 440 %s && visudo -cf %s`,
		rule, file, file, file,
	)
	output, err := runSudoCmd(client, password, script)
	if err != nil {
		return output, fmt.Errorf("failed to configure sudoers: %w", err)
	}

	if works() {
		return fmt.Sprintf("Created %s — NOPASSWD enabled for %s", file, user), nil
	}

	// Drop-in didn't take effect — try appending directly to /etc/sudoers.
	directScript := fmt.Sprintf(
		`grep -qxF "%s" /etc/sudoers 2>/dev/null || `+
			`(echo "%s" >> /etc/sudoers && visudo -cf /etc/sudoers)`,
		rule, rule,
	)
	directOut, directErr := runSudoCmd(client, password, directScript)
	if directErr != nil {
		return output + "\n" + directOut, fmt.Errorf("failed to append rule to /etc/sudoers: %w", directErr)
	}

	if !works() {
		return output + "\n" + directOut + "\nNOPASSWD still not effective",
			fmt.Errorf("rule written to both %s and /etc/sudoers but sudo -n still fails — check PAM config", file)
	}

	return fmt.Sprintf("Appended NOPASSWD rule to /etc/sudoers — enabled for %s", user), nil
}

// CreateRemoteUserWithPassword connects via password and creates a user on the remote host
// with an authorized public key and passwordless sudo.
// CreateRemoteUser creates a new user on the remote host with an authorized
// public key and passwordless sudo.
func CreateRemoteUser(client *ssh.Client, password, newUser, pubKey string, force bool) (string, error) {
	return createRemoteUser(client, password, newUser, pubKey, force)
}

// ErrUserExists is returned when the target user already exists on the remote
// host and force was not set. The caller can inspect this to prompt the user.
var ErrUserExists = fmt.Errorf("user already exists")

func createRemoteUser(client *ssh.Client, sudoPassword, newUser, pubKey string, force bool) (string, error) {
	// %q escapes control chars to Go-literal form (e.g. \n becomes literal
	// backslash-n in the shell), so a trailing newline from the stored key
	// would poison authorized_keys. Trim once up front.
	pubKey = strings.TrimSpace(pubKey)

	// Fingerprint for correlation with later scans. Best-effort: on parse
	// failure we still log the key prefix so the operator can eyeball it.
	pubFP := pubKeyFingerprint(pubKey)
	log.Printf("[sshcm] create-remote-user begin user=%s force=%t pub_fp=%s", newUser, force, pubFP)

	var out strings.Builder

	// 1. Check if user already exists (use runCmdRaw so transient errors surface)
	check := fmt.Sprintf(`id %s 2>/dev/null && echo EXISTS || echo MISSING`, newUser)
	checkRes, checkErr := runCmdRaw(client, check)
	if checkErr != nil {
		log.Printf("[sshcm] create-remote-user user=%s step=exists-check error=%v", newUser, checkErr)
		return checkRes, fmt.Errorf("failed to check if user %s exists: %w", newUser, checkErr)
	}

	userExists := strings.TrimSpace(checkRes) == "EXISTS"
	log.Printf("[sshcm] create-remote-user user=%s step=exists-check exists=%t", newUser, userExists)
	if userExists && !force {
		return fmt.Sprintf("User %s already exists on the remote host. Use the force option to proceed anyway (this will add SSH key access and NOPASSWD sudo to the existing account).", newUser), ErrUserExists
	}
	if userExists {
		out.WriteString(fmt.Sprintf("User %s already exists — skipping creation.\n", newUser))
	} else {
		// Create user with home dir, no password login
		res, err := runSudoCmd(client, sudoPassword,
			fmt.Sprintf("useradd -m -s /bin/bash %s", newUser))
		if err != nil {
			log.Printf("[sshcm] create-remote-user user=%s step=useradd error=%v", newUser, err)
			return res, fmt.Errorf("failed to create user %s: %w", newUser, err)
		}
		log.Printf("[sshcm] create-remote-user user=%s step=useradd ok", newUser)
		out.WriteString(fmt.Sprintf("Created user %s.\n", newUser))
	}

	// 2. Set up authorized_keys
	sshDir := fmt.Sprintf("/home/%s/.ssh", newUser)
	authKeys := fmt.Sprintf("%s/authorized_keys", sshDir)
	setupScript := fmt.Sprintf(
		`mkdir -p %s && `+
			`grep -qF %q %s 2>/dev/null || echo %q >> %s && `+
			`chown -R %s:%s %s && `+
			`chmod 700 %s && chmod 600 %s`,
		sshDir,
		pubKey, authKeys, pubKey, authKeys,
		newUser, newUser, sshDir,
		sshDir, authKeys,
	)
	res, err := runSudoCmd(client, sudoPassword, setupScript)
	if err != nil {
		log.Printf("[sshcm] create-remote-user user=%s step=authorized_keys path=%s error=%v", newUser, authKeys, err)
		return out.String() + res, fmt.Errorf("failed to setup authorized_keys: %w", err)
	}
	log.Printf("[sshcm] create-remote-user user=%s step=authorized_keys path=%s pub_fp=%s ok", newUser, authKeys, pubFP)
	out.WriteString(fmt.Sprintf("Authorized key added to %s.\n", authKeys))

	// 3. Configure passwordless sudo
	sudoFile := fmt.Sprintf("/etc/sudoers.d/%s-nopasswd", newUser)
	sudoRule := fmt.Sprintf("%s ALL=(ALL) NOPASSWD:ALL", newUser)
	sudoScript := fmt.Sprintf(
		`echo "%s" > %s && chmod 440 %s && visudo -cf %s`,
		sudoRule, sudoFile, sudoFile, sudoFile,
	)
	res, err = runSudoCmd(client, sudoPassword, sudoScript)
	if err != nil {
		log.Printf("[sshcm] create-remote-user user=%s step=sudoers path=%s error=%v", newUser, sudoFile, err)
		return out.String() + res, fmt.Errorf("failed to configure sudoers: %w", err)
	}
	log.Printf("[sshcm] create-remote-user user=%s step=sudoers path=%s ok", newUser, sudoFile)
	out.WriteString(fmt.Sprintf("NOPASSWD rule created at %s.\n", sudoFile))

	log.Printf("[sshcm] create-remote-user user=%s done pub_fp=%s", newUser, pubFP)
	return out.String(), nil
}

// pubKeyFingerprint returns the SHA256 fingerprint of an OpenSSH authorized_keys
// line, or a short placeholder if the line can't be parsed — cheap, for logs.
func pubKeyFingerprint(pubKey string) string {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pubKey))
	if err != nil {
		prefix := pubKey
		if len(prefix) > 30 {
			prefix = prefix[:30]
		}
		return fmt.Sprintf("unparseable(%q)", prefix)
	}
	return ssh.FingerprintSHA256(pub)
}

// ErrUserMissing is returned when the target user does not exist on the
// remote host. The caller can treat this as a no-op or surface it to the UI.
var ErrUserMissing = fmt.Errorf("user does not exist")

// ErrUserProtected is returned when the target user is a system account
// (UID < 1000) or one of the hard-blocked names (root, etc.), i.e. deleting
// it would break the box.
var ErrUserProtected = fmt.Errorf("user is protected and cannot be deleted")

// protectedUsernames lists accounts that must never be deleted by this tool
// even if somehow the UID check is bypassed. These are the common base-system
// users on every Linux distro.
var protectedUsernames = map[string]struct{}{
	"root":    {},
	"nobody":  {},
	"daemon":  {},
	"sync":    {},
	"bin":     {},
	"sys":     {},
	"systemd": {},
}

// DeleteRemoteUser removes a non-system user from the remote host. It will:
//
//  1. Refuse to delete "root", other hard-blocked names, UID<1000, or the
//     current SSH login user (so we never lock ourselves out).
//  2. Terminate any processes owned by the user (TERM, then KILL).
//  3. Run userdel (with -r when removeHome is true).
//  4. Remove the /etc/sudoers.d/<user>-nopasswd drop-in if present.
//
// The returned string is the human-readable operation log; the error is
// non-nil on failure or for the well-known sentinel cases above.
func DeleteRemoteUser(client *ssh.Client, sudoPassword, loginUser, targetUser string, removeHome bool) (string, error) {
	return deleteRemoteUser(client, sudoPassword, loginUser, targetUser, removeHome)
}

func deleteRemoteUser(client *ssh.Client, sudoPassword, loginUser, targetUser string, removeHome bool) (string, error) {
	var out strings.Builder

	if _, blocked := protectedUsernames[targetUser]; blocked {
		return "", fmt.Errorf("%w: %q is a protected system account", ErrUserProtected, targetUser)
	}
	if loginUser != "" && targetUser == loginUser {
		return "", fmt.Errorf("%w: refusing to delete the SSH login user %q (would lock this tool out)", ErrUserProtected, targetUser)
	}

	// 1. Verify the user exists and is not a system account.
	probe := fmt.Sprintf(
		`if id %s >/dev/null 2>&1; then uid=$(id -u %s); echo "UID=$uid"; else echo MISSING; fi`,
		targetUser, targetUser,
	)
	probeOut, probeErr := runCmdRaw(client, probe)
	if probeErr != nil {
		return probeOut, fmt.Errorf("probe user %s: %w", targetUser, probeErr)
	}
	probeOut = strings.TrimSpace(probeOut)
	if probeOut == "MISSING" {
		return fmt.Sprintf("User %s does not exist on the remote host — nothing to delete.", targetUser), ErrUserMissing
	}
	var uid int
	if _, err := fmt.Sscanf(probeOut, "UID=%d", &uid); err != nil {
		return probeOut, fmt.Errorf("parse uid for %s from %q: %w", targetUser, probeOut, err)
	}
	if uid < 1000 {
		return "", fmt.Errorf("%w: %q has UID %d (<1000, reserved for system accounts)", ErrUserProtected, targetUser, uid)
	}
	out.WriteString(fmt.Sprintf("Target user %s found (uid=%d).\n", targetUser, uid))

	// 2. Terminate processes owned by the user. Best-effort: either command
	// may legitimately return non-zero if the user has no live processes.
	killScript := fmt.Sprintf(
		`pkill -TERM -u %s >/dev/null 2>&1; sleep 1; pkill -KILL -u %s >/dev/null 2>&1; true`,
		targetUser, targetUser,
	)
	if _, err := runSudoCmd(client, sudoPassword, killScript); err != nil {
		return out.String(), fmt.Errorf("terminate processes for %s: %w", targetUser, err)
	}
	out.WriteString(fmt.Sprintf("Sent TERM then KILL to any processes owned by %s.\n", targetUser))

	// 3. Delete the user (and optionally its home directory).
	userdelFlag := ""
	if removeHome {
		userdelFlag = "-r "
	}
	delScript := fmt.Sprintf(`userdel %s%s`, userdelFlag, targetUser)
	delOut, delErr := runSudoCmd(client, sudoPassword, delScript)
	if delErr != nil {
		return out.String() + delOut, fmt.Errorf("userdel %s: %w", targetUser, delErr)
	}
	if removeHome {
		out.WriteString(fmt.Sprintf("Deleted user %s and its home directory.\n", targetUser))
	} else {
		out.WriteString(fmt.Sprintf("Deleted user %s (home directory preserved).\n", targetUser))
	}

	// 4. Remove the NOPASSWD drop-in we add in createRemoteUser, if present.
	// We also remove any lingering lock entries (shadow backups) that userdel
	// occasionally leaves when processes are still settling.
	sudoFile := fmt.Sprintf("/etc/sudoers.d/%s-nopasswd", targetUser)
	cleanupScript := fmt.Sprintf(`rm -f %s /etc/subuid.lock /etc/subgid.lock`, sudoFile)
	if _, err := runSudoCmd(client, sudoPassword, cleanupScript); err != nil {
		return out.String(), fmt.Errorf("cleanup sudoers drop-in %s: %w", sudoFile, err)
	}
	out.WriteString(fmt.Sprintf("Removed sudoers drop-in %s (if it existed).\n", sudoFile))

	return out.String(), nil
}

// DockerStatus holds info about Docker installation on the remote host.
type DockerStatus struct {
	Installed        bool   `json:"installed"`
	DockerVersion    string `json:"docker_version,omitempty"`
	ComposeVersion   string `json:"compose_version,omitempty"`
	UserInGroup      bool   `json:"user_in_group"`
	NeedsSudo        bool   `json:"needs_sudo"`
	GroupFixApplied  bool   `json:"group_fix_applied,omitempty"`
	Message          string `json:"message"`
}

// CheckAndFixDockerGroup checks Docker installation and optionally adds user to docker group.
func CheckAndFixDockerGroup(client *ssh.Client, user, password string, fix bool) (*DockerStatus, error) {
	return checkAndFixDockerGroup(client, user, password, fix)
}

func checkAndFixDockerGroup(client *ssh.Client, user, password string, fix bool) (*DockerStatus, error) {
	// Batch: docker version, compose version, group membership, sudo check
	raw := runCmd(client, `echo "$(docker --version 2>/dev/null)"`+
		`; echo "---SEP---"`+
		`; echo "$(docker compose version 2>/dev/null || docker-compose --version 2>/dev/null)"` +
		`; echo "---SEP---"`+
		`; id -nG 2>/dev/null`+
		`; echo "---SEP---"`+
		`; docker ps >/dev/null 2>&1 && echo OK || echo NEEDS_SUDO`)

	parts := strings.Split(raw, "---SEP---")
	field := func(i int) string {
		if i < len(parts) {
			return strings.TrimSpace(parts[i])
		}
		return ""
	}

	status := &DockerStatus{}

	status.DockerVersion = field(0)
	status.ComposeVersion = field(1)
	groups := field(2)
	dockerCheck := field(3)

	if status.DockerVersion == "" {
		status.Message = "Docker is not installed on this host."
		return status, nil
	}
	status.Installed = true

	// Check if user is in docker group
	for _, g := range strings.Fields(groups) {
		if g == "docker" {
			status.UserInGroup = true
			break
		}
	}

	status.NeedsSudo = dockerCheck == "NEEDS_SUDO"

	if !status.NeedsSudo {
		status.Message = fmt.Sprintf("Docker OK. User %s can run docker without sudo.", user)
		return status, nil
	}

	if !fix {
		if status.UserInGroup {
			status.Message = fmt.Sprintf("User %s is in docker group but still needs sudo. Try logging out and back in, or run: newgrp docker", user)
		} else {
			status.Message = fmt.Sprintf("User %s is not in the docker group. Run this operation with fix enabled to add them.", user)
		}
		return status, nil
	}

	// Fix: add user to docker group
	if !status.UserInGroup {
		cmd := fmt.Sprintf("usermod -aG docker %s", user)
		var err error
		if password != "" {
			_, err = runSudoCmd(client, password, cmd)
		} else {
			_, err = runCmdRaw(client, fmt.Sprintf("sudo -n %s", cmd))
		}
		if err != nil {
			status.Message = fmt.Sprintf("Failed to add %s to docker group: %s", user, err)
			return status, nil
		}
		status.UserInGroup = true
		status.GroupFixApplied = true
	}

	status.Message = fmt.Sprintf("User %s added to docker group. A new SSH session is required for the change to take effect.", user)
	return status, nil
}

// NginxCleanupStatus holds the result of a nginx cleanup operation.
type NginxCleanupStatus struct {
	Found          bool               `json:"found"`
	IsNative       bool               `json:"is_native"`
	IsContainer    bool               `json:"is_container"`
	BackupPath     string             `json:"backup_path,omitempty"`
	Steps          []NginxCleanupStep `json:"steps"`
	PackageManager string             `json:"package_manager,omitempty"`
	Message        string             `json:"message"`
}

// NginxCleanupStep represents one step in the cleanup process.
type NginxCleanupStep struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "success", "failed", "skipped"
	Output string `json:"output,omitempty"`
}

// CleanupNginx detects and removes non-containerized nginx from a remote host.
func CleanupNginx(client *ssh.Client, password string, purge bool) (result *NginxCleanupStatus, retErr error) {
	defer func() {
		if rv := recover(); rv != nil {
			result = &NginxCleanupStatus{
				Message: fmt.Sprintf("internal error during cleanup: %v", rv),
			}
			retErr = fmt.Errorf("panic: %v", rv)
		}
	}()

	status := &NginxCleanupStatus{}

	// Step 1: Detect nginx — systemctl, which, and docker check
	const sep = "---SEP---"
	detectCmd := `systemctl is-active nginx 2>/dev/null || echo inactive` +
		`; echo '` + sep + `'` +
		`; which nginx 2>/dev/null || echo not_found` +
		`; echo '` + sep + `'` +
		`; docker ps --filter name=nginx --format '{{.Names}}' 2>/dev/null || sudo -n docker ps --filter name=nginx --format '{{.Names}}' 2>/dev/null` +
		`; echo '` + sep + `'` +
		`; which apt 2>/dev/null && echo apt || (which dnf 2>/dev/null && echo dnf) || (which yum 2>/dev/null && echo yum) || echo unknown`

	detectRaw := runCmd(client, detectCmd)
	parts := strings.Split(detectRaw, sep)
	detectField := func(i int) string {
		if i < len(parts) {
			return strings.TrimSpace(parts[i])
		}
		return ""
	}

	systemctlActive := detectField(0)
	whichNginx := detectField(1)
	dockerNginx := detectField(2)
	pkgMgr := detectField(3)
	// Extract just the package manager name from last line
	pkgLines := splitLines(pkgMgr)
	if len(pkgLines) > 0 {
		pkgMgr = pkgLines[len(pkgLines)-1]
	}
	status.PackageManager = pkgMgr

	hasNativeNginx := systemctlActive == "active" || (whichNginx != "" && whichNginx != "not_found")
	hasContainerNginx := dockerNginx != ""

	if !hasNativeNginx && !hasContainerNginx {
		status.Found = false
		status.Message = "Nginx not found on this host (neither native nor containerized)."
		return status, nil
	}

	status.Found = true
	status.IsContainer = hasContainerNginx
	status.IsNative = hasNativeNginx

	if !hasNativeNginx && hasContainerNginx {
		status.Message = fmt.Sprintf("Nginx is running only inside Docker container(s): %s. Use Docker to manage it instead.", dockerNginx)
		return status, nil
	}

	if hasContainerNginx {
		status.Message = "Warning: nginx is running both natively and in containers. Proceeding to clean up the native installation only."
	}

	// Step 2: Backup /etc/nginx/
	backupFile := fmt.Sprintf("/tmp/nginx-backup-%s.tar.gz", strings.ReplaceAll(
		strings.ReplaceAll(runCmd(client, "date +%Y%m%d%H%M%S"), "\n", ""), " ", ""))
	if backupFile == "/tmp/nginx-backup-.tar.gz" {
		backupFile = "/tmp/nginx-backup-manual.tar.gz"
	}

	backupOut, backupErr := runSudoCmd(client, password,
		fmt.Sprintf("tar -czf %s /etc/nginx/ 2>&1", backupFile))
	if backupErr != nil {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Backup /etc/nginx/", Status: "failed", Output: backupOut,
		})
		status.Message = "Backup failed — aborting cleanup to preserve configuration."
		return status, nil
	}
	status.BackupPath = backupFile
	status.Steps = append(status.Steps, NginxCleanupStep{
		Name: "Backup /etc/nginx/", Status: "success", Output: backupFile,
	})

	// Step 3: Stop nginx service
	stopOut, stopErr := runSudoCmd(client, password, "systemctl stop nginx 2>&1")
	if stopErr != nil {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Stop nginx service", Status: "failed", Output: stopOut,
		})
		status.Message = "Failed to stop nginx — aborting further steps."
		return status, nil
	}
	status.Steps = append(status.Steps, NginxCleanupStep{
		Name: "Stop nginx service", Status: "success", Output: stopOut,
	})

	// Step 4: Disable nginx service
	disableOut, disableErr := runSudoCmd(client, password, "systemctl disable nginx 2>&1")
	if disableErr != nil {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Disable nginx service", Status: "failed", Output: disableOut,
		})
	} else {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Disable nginx service", Status: "success", Output: disableOut,
		})
	}

	// Step 5: Purge (optional)
	if !purge {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Purge nginx packages", Status: "skipped", Output: "Purge not requested",
		})
		status.Message = fmt.Sprintf("Nginx stopped and disabled. Config backed up to %s.", backupFile)
		return status, nil
	}

	var purgeCmd string
	switch pkgMgr {
	case "apt":
		purgeCmd = "apt purge nginx nginx-common nginx-full nginx-core nginx-light -y 2>&1 && apt autoremove -y 2>&1"
	case "dnf":
		purgeCmd = "dnf remove nginx -y 2>&1"
	case "yum":
		purgeCmd = "yum remove nginx -y 2>&1"
	default:
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Purge nginx packages", Status: "failed", Output: "Unknown package manager: " + pkgMgr,
		})
		status.Message = fmt.Sprintf("Nginx stopped and disabled but could not purge (unknown package manager). Config backed up to %s.", backupFile)
		return status, nil
	}

	purgeOut, purgeErr := runSudoCmd(client, password, purgeCmd)
	if purgeErr != nil {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Purge nginx packages", Status: "failed", Output: purgeOut,
		})
		status.Message = fmt.Sprintf("Nginx stopped and disabled but purge failed. Config backed up to %s.", backupFile)
	} else {
		status.Steps = append(status.Steps, NginxCleanupStep{
			Name: "Purge nginx packages", Status: "success", Output: purgeOut,
		})
		status.Message = fmt.Sprintf("Nginx fully removed. Config backed up to %s.", backupFile)
	}

	return status, nil
}

// RemoteKeyInfo holds information about an SSH key found on the remote host.
type RemoteKeyInfo struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Source      string `json:"source"` // "authorized_keys" or "private_key"
}

// ListRemoteKeysWithPassword connects via password and lists SSH keys on the remote host.
// ListRemoteKeys lists SSH keys found on the remote host.
func ListRemoteKeys(client *ssh.Client) ([]RemoteKeyInfo, error) {
	return listRemoteKeys(client)
}

func listRemoteKeys(client *ssh.Client) ([]RemoteKeyInfo, error) {
	var keys []RemoteKeyInfo

	// List authorized_keys entries with fingerprints
	authKeys := runCmd(client, `while IFS= read -r line; do
		echo "$line" | ssh-keygen -lf - 2>/dev/null
	done < ~/.ssh/authorized_keys 2>/dev/null`)
	for _, line := range splitLines(authKeys) {
		parts := strings.Fields(line)
		if len(parts) >= 3 {
			name := ""
			if len(parts) >= 4 {
				name = parts[len(parts)-1]
				// Remove parenthesized key type at end if present
				if strings.HasPrefix(name, "(") {
					name = ""
					if len(parts) >= 5 {
						name = parts[len(parts)-2]
					}
				}
			}
			keys = append(keys, RemoteKeyInfo{
				Name:        name,
				Type:        strings.Trim(parts[len(parts)-1], "()"),
				Fingerprint: parts[1],
				Source:      "authorized_keys",
			})
		}
	}

	// List private key files in ~/.ssh/
	privKeys := runCmd(client, `for f in ~/.ssh/id_*; do
		[ -f "$f" ] && [ ! "${f%.pub}" != "$f" ] || continue
		[ -f "$f.pub" ] || continue
		fp=$(ssh-keygen -lf "$f.pub" 2>/dev/null)
		[ -n "$fp" ] && echo "$(basename $f)|$fp"
	done 2>/dev/null`)
	for _, line := range splitLines(privKeys) {
		parts := strings.SplitN(line, "|", 2)
		if len(parts) != 2 {
			continue
		}
		fpParts := strings.Fields(parts[1])
		if len(fpParts) < 3 {
			continue
		}
		keys = append(keys, RemoteKeyInfo{
			Name:        parts[0],
			Type:        strings.Trim(fpParts[len(fpParts)-1], "()"),
			Fingerprint: fpParts[1],
			Source:      "private_key",
		})
	}

	return keys, nil
}

// cpuSampleCmd measures CPU usage over one second, before the scan does any
// work, and keeps it in $CPU; cpuPrintCmd prints it later in the same shell.
// A window bracketing the scan's own probes reads the scan, not the host (94%
// on an idle 2-vCPU VM). /proc/stat busy/total delta; `top` only when
// /proc/stat is unreadable. BRIDGE_ROOT is the tests' fake root.
const cpuSampleCmd = `STAT="${BRIDGE_ROOT}/proc/stat"; ` +
	`if [ -r "$STAT" ]; then ` +
	`C1=$(awk '/^cpu /{print $2+$3+$4, $2+$3+$4+$5}' "$STAT"); sleep 1; ` +
	`C2=$(awk '/^cpu /{print $2+$3+$4, $2+$3+$4+$5}' "$STAT"); ` +
	`CPU=$(echo "$C1 $C2" | awk '{ if(($4-$2)>0) printf "%.0f%%", ($3-$1)/($4-$2)*100; else print "0%" }'); ` +
	`else ` +
	`CPU=$(top -bn2 2>/dev/null | grep '^%Cpu' | tail -1 | awk '{printf "%.0f%%", 100-$8}'); ` +
	`fi`

const cpuPrintCmd = `echo "$CPU"`

// Docker is non-essential to the scan — if the daemon hangs (busy engine,
// stale socket, network namespace issue) we don't want it to stall the entire
// capture. 8 seconds is long enough for `docker ps` on a host with hundreds of
// containers, short enough that two attempts (direct + sudo retry) can't blow
// past 16s.
const dockerTimeout = 8 * time.Second

// dockerPsAndStats runs `docker ps` and `docker stats` through run. Only ps
// decides whether the container list is known (warnings): a failed stats
// costs the CPU/MEM figures, never the list.
func dockerPsAndStats(run func(cmd string) (string, error), warnings map[string]bool) (ps, stats string) {
	ps = captureDocker(run,
		`docker ps --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'`,
		`sudo -n docker ps --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}' 2>/dev/null`,
		warnings,
	)
	stats = captureDocker(run,
		`docker stats --no-stream --format '{{.Name}}  CPU:{{.CPUPerc}}  MEM:{{.MemUsage}}  NET:{{.NetIO}}'`,
		`sudo -n docker stats --no-stream --format '{{.Name}}  CPU:{{.CPUPerc}}  MEM:{{.MemUsage}}  NET:{{.NetIO}}' 2>/dev/null`,
		map[string]bool{},
	)
	return ps, stats
}

// captureDocker tries a docker command without sudo first. If the output
// contains "permission denied" or "connect: ...", it retries with sudo -n
// and sets a warning flag so the scan records the issue.
func captureDocker(run func(cmd string) (string, error), cmd, sudoCmd string, warnings map[string]bool) string {
	out, execErr := run(cmd)
	raw := strings.TrimSpace(string(out))
	lower := strings.ToLower(raw)

	// Docker not installed or not in PATH — skip silently
	if strings.Contains(lower, "not found") || strings.Contains(lower, "no such file") {
		return ""
	}

	// Permission / daemon issues — try with sudo
	needsSudo := execErr != nil &&
		(strings.Contains(lower, "permission denied") ||
			strings.Contains(lower, "connect:") ||
			strings.Contains(lower, "cannot connect to the docker daemon"))

	if needsSudo {
		// Try with sudo — bounded by the same docker timeout so a stuck
		// daemon doesn't double the budget. runCmdWithDeadline already
		// closes the session on timeout, so sudo's own prompt timeout
		// can't pin the scan either.
		sudoOut, sudoErr := run(sudoCmd)
		if sudoErr == nil {
			// sudo worked (even if output is empty = 0 containers)
			warnings["docker_requires_sudo"] = true
			return strings.TrimSpace(cleanCommandOutput(sudoOut, nil))
		}
		warnings["docker_permission_denied"] = true
		warnings["docker_unreadable"] = true
		return ""
	}

	// Command failed for other reasons (daemon stopped, timeout, …) — skip
	// silently, but flag the container list as unknown rather than empty:
	// service reconciliation must not take "" as "every container is gone".
	if execErr != nil {
		warnings["docker_unreadable"] = true
		return ""
	}

	return cleanCommandOutput(raw, warnings)
}

func cleanCommandOutput(raw string, warnings map[string]bool) string {
	if raw == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		// `sudo -S` writes `[sudo] password for <user>: ` to stderr with no
		// trailing newline. When the caller merges stderr into stdout
		// (`2>&1`), that prompt gets glued onto the front of the first real
		// output line. Strip any such prefix (and a standalone prompt line)
		// so line-oriented parsers downstream see only the real output.
		if idx := strings.Index(line, "[sudo] password for "); idx >= 0 {
			if colon := strings.Index(line[idx:], ": "); colon >= 0 {
				line = line[:idx] + line[idx+colon+2:]
			}
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "/dev/null") && strings.Contains(lower, "permission denied") {
			if warnings != nil {
				warnings["remote_dev_null_permission"] = true
			}
			continue
		}
		filtered = append(filtered, trimmed)
	}
	return strings.Join(filtered, "\n")
}

func safeIndex(parts []string, i int) string {
	if i < len(parts) {
		return parts[i]
	}
	return ""
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// nonUserLoginTokens are bookkeeping "users" that `last` emits for system
// events rather than real sessions. Filtered out before per-user grouping
// so reboots don't displace actual logins from the cap.
var nonUserLoginTokens = map[string]bool{
	"":         true,
	"reboot":   true,
	"shutdown": true,
	"wtmp":     true,
	"runlevel": true,
}

// groupLoginsByUser parses `last`'s flat output and returns up to perUser
// most-recent entries for every real user. `last` orders newest-first, so
// the first perUser entries we see for any given user are the most
// recent. Each line's format is:
//
//	<user> <tty> <from> <Day> <Mon> <date> <time> [- <end> [(<dur>)] | still logged in]
//
// We keep `From` (column 3) and join columns 4..end as `When` so the
// frontend can render the same context the operator sees at a terminal.
func groupLoginsByUser(lines []string, perUser int) map[string][]LoginEntry {
	out := map[string][]LoginEntry{}
	if perUser <= 0 {
		return out
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		user := fields[0]
		if nonUserLoginTokens[strings.ToLower(user)] {
			continue
		}
		if len(out[user]) >= perUser {
			continue
		}
		from := safeIndex(fields, 2)
		when := strings.Join(fields[3:], " ")
		out[user] = append(out[user], LoginEntry{From: from, When: when})
	}
	return out
}

func captureVMInfo(client *ssh.Client, sudoPassword string) (*VMInfo, error) {
	warnFlags := map[string]bool{}

	// Per-session timing helper so the operator (and future-me) can see
	// which sessions dominate scan latency without needing to read this
	// function. Logs only when a session takes more than a small floor —
	// most healthy sessions complete in <100ms and aren't worth the noise.
	scanStart := time.Now()
	timeSession := func(name string, since time.Time) {
		elapsed := time.Since(since)
		if elapsed >= 200*time.Millisecond {
			log.Printf("[sshscan] %s took %s", name, elapsed)
		}
	}
	defer func() {
		log.Printf("[sshscan] captureVMInfo total %s", time.Since(scanStart))
	}()

	// ── Sessions 0+1+2+3 collapsed into one SSH call ──
	// Hosts with high per-channel SSH overhead (5s+ for PAM/auth) made
	// the four startup probes cost ~16s sequentially even though their
	// remote work is sub-second. By chaining everything through a
	// single shell session, we pay the channel-open cost once and let
	// the remote shell run all four probes back-to-back. The CPU sample
	// comes first, over its own second (cpuSampleCmd): it costs 1 s and
	// measures the host, not this batch.
	const delimSession = "---SESSION---"
	const delim = "---FIELD---"
	const delim2 = "---SECTION---"

	startupCmd := strings.Join([]string{
		// Session 0: CPU usage, sampled before any probe runs (cpuSampleCmd).
		cpuSampleCmd,
		`echo '` + delimSession + `'`,

		// Session 1: hardware metrics, 14 fields delimited by FIELD.
		`echo "$(nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null)"`,
		`echo '` + delim + `'`,
		`free -h 2>/dev/null | awk '/^Mem:/{print $2}'`,
		`echo '` + delim + `'`,
		`free -h 2>/dev/null | awk '/^Mem:/{print $3}'`,
		`echo '` + delim + `'`,
		`free 2>/dev/null | awk '/^Mem:/{printf "%.0f%%", $3/$2*100}'`,
		`echo '` + delim + `'`,
		`df -h / 2>/dev/null | awk 'NR==2{print $2}'`,
		`echo '` + delim + `'`,
		`df -h / 2>/dev/null | awk 'NR==2{print $3}'`,
		`echo '` + delim + `'`,
		`df -h / 2>/dev/null | awk 'NR==2{print $5}'`,
		`echo '` + delim + `'`,
		`free -h 2>/dev/null | awk '/^Swap:/{print $2}'`,
		`echo '` + delim + `'`,
		`free -h 2>/dev/null | awk '/^Swap:/{print $3}'`,
		`echo '` + delim + `'`,
		`cat /etc/os-release 2>/dev/null | grep '^PRETTY_NAME=' | cut -d'"' -f2 || uname -s`,
		`echo '` + delim + `'`,
		`uname -r`,
		`echo '` + delim + `'`,
		`uptime -p 2>/dev/null || uptime`,
		`echo '` + delim + `'`,
		`hostname -f 2>/dev/null || hostname`,
		`echo '` + delim + `'`,
		`cat /proc/loadavg 2>/dev/null | awk '{print $1, $2, $3}'`,
		`echo '` + delim + `'`,
		`who 2>/dev/null | wc -l`,
		`echo '` + delim + `'`,
		`uname -m`,
		`echo '` + delim + `'`,
		// needs-restarting -r exits 1 when a reboot is needed (rpm hosts).
		`if [ -f /var/run/reboot-required ]; then echo yes; elif command -v needs-restarting >/dev/null 2>&1; then needs-restarting -r >/dev/null 2>&1; [ $? -eq 1 ] && echo yes; fi`,
		`echo '` + delimSession + `'`,

		// Session 2: public IP. Tightened to 1.5s per attempt so a
		// firewalled host doesn't burn 6s on the curl chain.
		`curl -s --max-time 1.5 ifconfig.me 2>/dev/null || curl -s --max-time 1.5 icanhazip.com 2>/dev/null`,
		`echo`,
		`echo '` + delimSession + `'`,

		// Session 3: logins + services + service-details + listening
		// ports. last -500 gives per-user grouping enough headroom even
		// for hosts where one busy account dominates.
		loginsServicesPortsScript(delim2),
		`echo '` + delimSession + `'`,

		// Session 0 part 2: print the figure sampled at the start.
		cpuPrintCmd,
		`echo '` + delimSession + `'`,

		// Session 4: does root need a password here? (noPasswdProbeCmd)
		noPasswdProbeCmd,
	}, "; ")

	sStartup := time.Now()
	startupRaw := runCmdWithWarnings(client, startupCmd, warnFlags)
	startupSections := strings.Split(startupRaw, delimSession)
	startupSection := func(i int) string {
		if i < len(startupSections) {
			return strings.TrimSpace(startupSections[i])
		}
		return ""
	}
	timeSession("sessions 0-3 startup-batch", sStartup)

	// Session 1: parse the 14 hardware fields.
	hardwareRaw := startupSection(1)
	fields := strings.Split(hardwareRaw, delim)
	field := func(i int) string {
		if i < len(fields) {
			return strings.TrimSpace(fields[i])
		}
		return ""
	}

	// Session 0 (deferred): CPU usage from the post-batch /proc/stat
	// delta. Empty when /proc/stat fallback failed.
	cpuUsage := strings.TrimSpace(startupSection(4))

	// A host with no stored password whose root needs none (a key-only host
	// with NOPASSWD) is scanned as root all the same: from here on every
	// root probe runs through `sudo -n` (NoPassword).
	noPasswd := parseNoPasswdProbe(startupSection(5))
	sudoPassword = elevationSecret(sudoPassword, noPasswd)

	info := &VMInfo{
		CPU:         field(0) + " vCPU",
		CPUUsage:    cpuUsage,
		SudoNoPasswd: noPasswd,
		RAM:         field(1),
		RAMUsed:     field(2),
		RAMPercent:  field(3),
		Storage:     field(4),
		StorageUsed: field(5),
		DiskPercent: field(6),
		SwapTotal:   field(7),
		SwapUsed:    field(8),
		OS:          field(9),
		Kernel:      field(10),
		Uptime:      field(11),
		Hostname:    field(12),
		LoadAvg:     field(13),
		Users:       field(14),
		Arch:        field(15),

		RebootRequired: field(16) == "yes",
	}

	// Session 2: public IP (single line).
	info.PublicIP = strings.TrimSpace(startupSection(2))

	// Session 3: logins + services + service-details + listening ports.
	listRaw := startupSection(3)
	sections := strings.Split(listRaw, delim2)
	section := func(i int) string {
		if i < len(sections) {
			return strings.TrimSpace(sections[i])
		}
		return ""
	}
	info.LastLogins = splitLines(section(0))
	info.Services = cleanServiceBinaries(splitLines(section(1)))
	info.ServiceDetails = splitLines(section(2))
	info.Ports = splitLines(section(3))

	// ── Sessions 4-9 + key-enum + remote users — all in one parallel block ──
	//
	// On hosts where each SSH channel-open carries 5+ seconds of PAM/auth
	// overhead (we've seen this on AWS-heavy stacks with custom PAM
	// stacks), running these sequentially is the dominant cost of the
	// whole scan. Every session below is independent of the others —
	// each writes to a private local variable and we fold the results
	// into `info` after wg.Wait(). 9 goroutines stays under the OpenSSH
	// stock MaxSessions=10 default; if a downstream sshd is more
	// restrictive, channels just queue and we end up no slower than
	// sequential.
	//
	// `collectHostInventory` only reads PortsByProc/ListenPorts derived
	// from raw "<port> <proc>" rows, so we feed it a shadow PortOwner
	// list built straight from info.Ports — no need to wait for the
	// nginx/docker attribution that happens after the join.
	shadowPortOwners := make([]PortOwner, 0, len(info.Ports))
	for _, rawLine := range info.Ports {
		fields := strings.Fields(rawLine)
		if len(fields) == 0 {
			continue
		}
		port, convErr := strconv.Atoi(fields[0])
		if convErr != nil || port <= 0 {
			continue
		}
		proc := ""
		if len(fields) > 1 {
			proc = fields[1]
		}
		shadowPortOwners = append(shadowPortOwners, PortOwner{Port: port, Process: proc})
	}

	// SSH keys per user — authorized_keys and ~/.ssh/id_* for every real
	// account on the box. Output lines are pipe-delimited with a fixed
	// 5-field prefix so the fingerprint line (which never contains '|')
	// stays intact as the tail:
	//   KEY|<user>|<source>|<filename or empty>|<ssh-keygen -lf output>
	keyScanCmd := `current=$(whoami 2>/dev/null); ` +
		`getent passwd 2>/dev/null | awk -F: -v cur="$current" '($3 >= 1000 && $3 < 65534) || $3 == 0 || $1 == cur {print $1 ":" $6}' | sort -u | while IFS=: read -r usr home; do ` +
		`  [ -z "$usr" ] && continue; ` +
		`  sshdir="$home/.ssh"; ` +
		`  ak=$(cat "$sshdir/authorized_keys" 2>/dev/null); ` +
		`  [ -z "$ak" ] && ak=$(sudo -n cat "$sshdir/authorized_keys" 2>/dev/null); ` +
		`  if [ -n "$ak" ]; then ` +
		`    printf '%s\n' "$ak" | while IFS= read -r line; do ` +
		`      [ -z "$line" ] && continue; ` +
		`      case "$line" in \#*) continue;; esac; ` +
		`      fp=$(printf '%s' "$line" | ssh-keygen -lf - 2>/dev/null); ` +
		`      if [ -n "$fp" ]; then ` +
		`        printf 'KEY|%s|authorized_keys||%s\n' "$usr" "$fp"; ` +
		`      else ` +
		`        enc=$(printf '%s' "$line" | base64 | tr -d '\n'); ` +
		`        printf 'DROPPED|%s|authorized_keys||%s\n' "$usr" "$enc"; ` +
		`      fi; ` +
		`    done; ` +
		`  fi; ` +
		`  files=$(ls -1 "$sshdir" 2>/dev/null); ` +
		`  [ -z "$files" ] && files=$(sudo -n ls -1 "$sshdir" 2>/dev/null); ` +
		`  printf '%s\n' "$files" | while IFS= read -r fname; do ` +
		`    case "$fname" in ""|*.pub) continue;; esac; ` +
		`    case "$fname" in id_*) ;; *) continue;; esac; ` +
		`    pubpath="$sshdir/${fname}.pub"; ` +
		`    pub=$(cat "$pubpath" 2>/dev/null); ` +
		`    [ -z "$pub" ] && pub=$(sudo -n cat "$pubpath" 2>/dev/null); ` +
		`    [ -z "$pub" ] && continue; ` +
		`    fp=$(printf '%s' "$pub" | ssh-keygen -lf - 2>/dev/null); ` +
		`    if [ -n "$fp" ]; then ` +
		`      printf 'KEY|%s|private_key|%s|%s\n' "$usr" "$fname" "$fp"; ` +
		`    else ` +
		`      enc=$(printf '%s' "$pub" | base64 | tr -d '\n'); ` +
		`      printf 'DROPPED|%s|private_key|%s|%s\n' "$usr" "$fname" "$enc"; ` +
		`    fi; ` +
		`  done; ` +
		`done; true`
	const delimEnhanced = "---ENHANCED---"
	enhancedCmd := `systemctl list-units --type=service --state=running --no-pager --plain 2>/dev/null | awk 'NR>0 && $1 ~ /\.service$/ {unit=$1; desc=""; for(i=5;i<=NF;i++) desc=desc" "$i; print unit "\t" desc}'` +
		`; echo '` + delimEnhanced + `'` +
		`; dpkg-query -W -f='${Package}\t${Version}\n' nginx apache2 postgresql mysql-server redis-server nodejs python3 php docker-ce 2>/dev/null || rpm -qa --queryformat '%{NAME}\t%{VERSION}\n' 2>/dev/null | grep -iE '(nginx|httpd|postgresql|mysql|redis|nodejs|python3|php|docker-ce)'` +
		`; echo '` + delimEnhanced + `'` +
		`; crontab -l 2>/dev/null` +
		`; echo '` + delimEnhanced + `'` +
		`; ufw status 2>/dev/null || iptables -L -n 2>/dev/null | head -20 || echo 'no firewall detected'`

	parStart := time.Now()
	var wg sync.WaitGroup
	var (
		// Goroutine outputs — each goroutine writes to its own variable.
		// We fold these into `info` after wg.Wait() to avoid concurrent
		// writes to the shared struct.
		cronInfo       *CronInfo
		sshPolicy      *SSHAuthPolicy
		storageRaw     string
		releaseRaw     string
		rancherRaw     string
		nginxConfig    string
		webServers     []WebServer
		gitRemotes     []GitRemote
		gitComplete    bool
		hostInv        *hostInventory
		dockerPsRaw    string
		dockerStatsRaw string
		procDetails    []ProcessDetail
		keysRaw        string
		keyElevated    bool
		enhancedRaw    string
		remoteUsersRaw string
		resourceTop    *ResourceUsageSnapshot
		hostDeps       DepScope
		containerDeps  []DepScope
	)

	wg.Add(10)
	go func() {
		defer wg.Done()
		s := time.Now()
		cronInfo = captureCronInfo(client, sudoPassword)
		timeSession("[par] session 6b cron", s)
		// Git checkouts on the host and in containers, chained here (cron
		// is quick) so the block keeps 10 sessions.
		s = time.Now()
		gitRemotes, gitComplete = collectGitRemotes(client, sudoPassword)
		timeSession("[par] session 6b+ git remotes", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		sshPolicy = scanSSHAuthPolicy(client, sudoPassword)
		timeSession("[par] session 7c sshd-policy", s)
		// Partitions, disks and LVM, chained here (a quick session).
		s = time.Now()
		storageRaw = collectStorage(client, sudoPassword)
		timeSession("[par] session 7d storage", s)
		// Release risks, chained after storage (same reason).
		s = time.Now()
		releaseRaw = collectReleaseRisks(client, sudoPassword)
		timeSession("[par] session 7e release-risks", s)
		// Rancher 1.6 ports published through iptables DNAT (rancher.go).
		s = time.Now()
		rancherRaw = collectRancherPorts(client, sudoPassword)
		timeSession("[par] session 7f rancher-ports", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		// nginx -T, apachectl -S and php-fpm pools on the host and in every
		// running container — one session (webservers.go).
		webServers, nginxConfig = collectWebServers(client, sudoPassword)
		timeSession("[par] session 8 web-servers", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		hostInv = collectHostInventory(client, shadowPortOwners)
		timeSession("[par] session 9 host-inventory", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		dockerPsRaw, dockerStatsRaw = dockerPsAndStats(func(cmd string) (string, error) {
			return runCmdWithDeadline(client, cmd, dockerTimeout)
		}, warnFlags)
		// Container dependencies reuse what docker ps needed (sudo or
		// not) and stay in this goroutine, so the block keeps 10 sessions.
		if dockerPsRaw != "" && !warnFlags["docker_unreadable"] {
			pfx := ""
			if warnFlags["docker_requires_sudo"] {
				pfx = "sudo -n "
			}
			containerDeps = collectContainerDeps(client, dockerPsRaw, pfx)
		}
		timeSession("[par] sessions 4-5 docker", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		procDetails = captureProcessDetails(client, sudoPassword)
		timeSession("[par] process-details", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		// Elevated read first (root sees every home), unprivileged
		// fallback if no sudo password or sudo refuses it.
		if sudoPassword != "" {
			out, err := runSudoCmd(client, sudoPassword, keyScanCmd)
			if err != nil {
				log.Printf("[sshscan] key-enum sudo -S failed, falling back to unprivileged: %v", err)
			} else {
				keysRaw = out
				keyElevated = true
			}
		}
		if keysRaw == "" {
			keysRaw = runCmd(client, keyScanCmd)
		}
		timeSession("[par] key-enum", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		enhancedRaw = runCmd(client, enhancedCmd)
		timeSession("[par] session 6 enhanced-services", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		// Pulls real users (UID >= 1000, excluding `nobody` at 65534)
		// from getent so wizards can show a picker. Shell drives the
		// "no login shell" badge.
		remoteUsersRaw = runCmd(client,
			`current=$(whoami 2>/dev/null); `+
				`getent passwd 2>/dev/null | `+
				`awk -F: -v cur="$current" '$3 >= 1000 && $3 < 65534 {is=($1==cur)?"1":"0"; print $1"|"$3"|"$6"|"$7"|"is}'`)
		timeSession("[par] session 7 remote-users", s)
		// Host dependencies in their own session, chained here: a timeout
		// costs only the inventory, never the service/agent detection.
		s = time.Now()
		hostDeps = collectHostDeps(client)
		timeSession("[par] session 7b host-dependencies", s)
	}()
	go func() {
		defer wg.Done()
		s := time.Now()
		// Top 10 by CPU and MEM, then the 10 largest files of every local
		// partition (find bounded at 45s, idle I/O priority).
		resourceTop = captureResourceTop(client, sudoPassword)
		timeSession("[par] resource-top", s)
	}()
	wg.Wait()
	timeSession("parallel block (max of 10)", parStart)

	// ── Fold parallel results into info ──
	info.Cron = cronInfo
	if sshPolicy != nil {
		info.SSHAuthPolicy = sshPolicy
	}
	nginxPortMap := parseNginxListens(nginxConfig)
	st := parseStorage(storageRaw)
	info.Filesystems, info.Disks, info.VolumeGroups = st.Filesystems, st.Disks, st.VolumeGroups
	if size, used, fullest, ok := StorageTotals(st.Filesystems); ok {
		info.Storage, info.StorageUsed = humanBytes(size), humanBytes(used)
		info.DiskPercent, info.DiskFullest = fmt.Sprintf("%.0f%%", fullest.UsedPct), fullest.Mount
	}
	info.ProcessDetails = procDetails
	info.ResourceTop = resourceTop
	info.Dependencies = append([]DepScope{hostDeps}, containerDeps...)

	// Parse docker output (sessions 4-5).
	for _, line := range splitLines(dockerPsRaw) {
		parts := strings.SplitN(line, "\t", 5)
		if len(parts) >= 3 {
			info.Containers = append(info.Containers, parts[1]+" ("+parts[2]+") "+safeIndex(parts, 3))
			info.ParsedContainers = append(info.ParsedContainers, ContainerInfo{
				ID:     parts[0],
				Name:   parts[1],
				Image:  parts[2],
				Status: safeIndex(parts, 3),
				Ports:  safeIndex(parts, 4),
			})
		} else {
			info.Containers = append(info.Containers, line)
		}
	}
	info.ContainerStats = splitLines(dockerStatsRaw)

	// Parse key-enum output.
	rawLines := splitLines(keysRaw)
	dropped := 0
	for _, line := range rawLines {
		parts := strings.SplitN(line, "|", 5)
		if len(parts) != 5 {
			dropped++
			log.Printf("[sshscan] key-enum dropped line reason=malformed_output raw=%q", line)
			continue
		}
		if parts[0] == "DROPPED" {
			// Sentinel emitted by the remote shell when `ssh-keygen -lf -`
			// returned nothing for a candidate key. Payload is base64-encoded
			// raw input so operators can see what was unparseable.
			dropped++
			dUser, dSource, dFname, encoded := parts[1], parts[2], parts[3], parts[4]
			if decoded, decErr := base64.StdEncoding.DecodeString(encoded); decErr == nil {
				log.Printf("[sshscan] key-enum dropped line user=%s source=%s fname=%s reason=ssh_keygen_failed raw=%q", dUser, dSource, dFname, string(decoded))
			} else {
				log.Printf("[sshscan] key-enum dropped line user=%s source=%s fname=%s reason=ssh_keygen_failed base64_decode_err=%v raw_b64=%q", dUser, dSource, dFname, decErr, encoded)
			}
			continue
		}
		if parts[0] != "KEY" {
			dropped++
			log.Printf("[sshscan] key-enum dropped line reason=unknown_prefix prefix=%q raw=%q", parts[0], line)
			continue
		}
		user, source, fname, fpLine := parts[1], parts[2], parts[3], parts[4]
		fields := strings.Fields(fpLine)
		if len(fields) < 3 {
			dropped++
			log.Printf("[sshscan] key-enum dropped line user=%s source=%s reason=malformed_ssh_keygen_output raw=%q", user, source, fpLine)
			continue
		}
		keyType := strings.Trim(fields[len(fields)-1], "()")
		var name string
		if source == "private_key" {
			name = fname
		} else {
			name = strings.Join(fields[2:len(fields)-1], " ")
			if name == "no comment" {
				name = ""
			}
		}
		info.SSHKeys = append(info.SSHKeys, SSHKeyInfo{
			User:        user,
			Name:        name,
			Type:        keyType,
			Fingerprint: fields[1],
			Source:      source,
		})
	}
	log.Printf("[sshscan] key-enum elevated=%t raw_lines=%d parsed=%d dropped=%d", keyElevated, len(rawLines), len(info.SSHKeys), dropped)

	// Parse session 6 enhanced output.
	enhancedSections := strings.Split(enhancedRaw, delimEnhanced)
	enhancedSection := func(i int) string {
		if i < len(enhancedSections) {
			return strings.TrimSpace(enhancedSections[i])
		}
		return ""
	}
	for _, line := range splitLines(enhancedSection(0)) {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) == 0 || parts[0] == "" {
			continue
		}
		desc := ""
		if len(parts) > 1 {
			desc = strings.TrimSpace(parts[1])
		}
		info.SystemdServices = append(info.SystemdServices, SystemdService{
			Unit:        parts[0],
			Description: desc,
			IsNative:    true, // default; cross-referenced with containers below
		})
	}
	// Cross-reference systemd ↔ docker containers (now both are populated).
	containerNames := map[string]bool{}
	for _, c := range info.Containers {
		parts := strings.SplitN(c, " ", 2)
		if len(parts) > 0 {
			containerNames[strings.ToLower(parts[0])] = true
		}
	}
	for i, svc := range info.SystemdServices {
		unitBase := strings.TrimSuffix(strings.ToLower(svc.Unit), ".service")
		for cname := range containerNames {
			if strings.Contains(unitBase, cname) || strings.Contains(cname, unitBase) {
				info.SystemdServices[i].IsNative = false
				break
			}
		}
	}
	pkgSource := "apt"
	for _, line := range splitLines(enhancedSection(1)) {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 || parts[0] == "" {
			continue
		}
		if strings.Contains(parts[1], ".el") || strings.Contains(parts[1], ".fc") {
			pkgSource = "rpm"
		}
		info.InstalledPackages = append(info.InstalledPackages, InstalledPackage{
			Name:    parts[0],
			Version: parts[1],
			Source:  pkgSource,
		})
	}
	info.CronJobs = splitLines(enhancedSection(2))
	info.FirewallStatus = enhancedSection(3)

	// Parse remote users (session 7).
	for _, line := range splitLines(remoteUsersRaw) {
		parts := strings.Split(line, "|")
		if len(parts) < 5 || parts[0] == "" {
			continue
		}
		uid, convErr := strconv.Atoi(parts[1])
		if convErr != nil {
			continue
		}
		shell := parts[3]
		hasLogin := shell != "" && !strings.HasSuffix(shell, "/nologin") && !strings.HasSuffix(shell, "/false")
		info.RemoteUsers = append(info.RemoteUsers, RemoteUserInfo{
			Name:      parts[0],
			UID:       uid,
			Home:      parts[2],
			Shell:     shell,
			HasLogin:  hasLogin,
			IsCurrent: parts[4] == "1",
		})
	}

	// ── Session 7b: per-user password status ──
	// Sequential after parallel because it depends on info.RemoteUsers.
	// `passwd -S <user>` requires root for foreign users; `passwd -Sa`
	// dumps everything via sudo when we have a working password.
	sPasswd := time.Now()
	passwdStatuses := map[string]string{}
	if sudoPassword != "" {
		if out, err := runSudoCmd(client, sudoPassword, "passwd -Sa 2>/dev/null"); err == nil {
			for _, line := range splitLines(out) {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					passwdStatuses[fields[0]] = fields[1]
				}
			}
		}
	}
	if len(passwdStatuses) == 0 && len(info.RemoteUsers) > 0 {
		// Best-effort: query every known user in a single SSH session.
		// `passwd -S <other>` usually requires root and returns nothing
		// for foreign accounts, but the current user's row always comes
		// back, and that's enough to surface its password status.
		var b strings.Builder
		for _, u := range info.RemoteUsers {
			b.WriteString("passwd -S ")
			b.WriteString(shellEscape(u.Name))
			b.WriteString(" 2>/dev/null; ")
		}
		out := runCmd(client, b.String())
		for _, line := range splitLines(out) {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				passwdStatuses[fields[0]] = fields[1]
			}
		}
	}
	for i, u := range info.RemoteUsers {
		if status, ok := passwdStatuses[u.Name]; ok {
			info.RemoteUsers[i].PasswordStatus = status
		}
	}
	timeSession("session 7b passwd-statuses", sPasswd)

	// ── Session 7d: per-user SSH login history (in-memory) ──
	loginsPerUser := groupLoginsByUser(info.LastLogins, 5)
	for i, u := range info.RemoteUsers {
		if entries, ok := loginsPerUser[u.Name]; ok {
			info.RemoteUsers[i].LastLogins = entries
		}
	}

	// Web servers: a host one whose systemd unit isn't running is "stopped".
	markStoppedHostServers(webServers, info.SystemdServices)
	info.WebServers = webServers
	info.GitRemotes, info.GitRemotesPartial = gitRemotes, gitRemotes != nil && !gitComplete
	if info.ReleaseRisks = parseReleaseRisks(releaseRaw); info.ReleaseRisks != nil {
		info.ReleaseRisks.Warnings = deriveReleaseWarnings(info)
	}

	// Deep facts (outbound flows, patch freshness) only in a background scan:
	// they add an extra root session and don't fit the 120 s synchronous test.
	if jobMode(client) {
		info.DeepFacts = collectDeepFacts(client, sudoPassword, info.Cron, info.Ports, info.WebServers)
		info.DBMeta = collectDBMeta(client, sudoPassword)
	}

	// Build a map of docker host port → container for fast lookup.
	dockerHostPorts := dockerHostPortMap(info.ParsedContainers)
	// Rancher 1.6 publishes through iptables DNAT: no listener in ss, so the
	// ports ss didn't list are appended after the loop.
	natPorts := parseRancherPorts(rancherRaw, info.ParsedContainers)
	for p, c := range natPorts {
		if dockerHostPorts[p] == nil {
			dockerHostPorts[p] = c
		}
	}

	// Annotate each listening port with its owner — the richer data the UI
	// renders when available. The existing info.Ports []string stays as-is
	// for backward compatibility with older scans and the legacy renderer.
	for _, rawLine := range info.Ports {
		fields := strings.Fields(rawLine)
		if len(fields) == 0 {
			continue
		}
		port, convErr := strconv.Atoi(fields[0])
		if convErr != nil || port <= 0 {
			continue
		}
		proc := ""
		if len(fields) > 1 {
			proc = fields[1]
		}
		delete(natPorts, port)
		po := PortOwner{Port: port, Process: proc}
		if c, ok := dockerHostPorts[port]; ok {
			po.OwnerType = "container"
			po.OwnerName = c.Name
			po.Target = c.Image
		} else if names, ok := nginxPortMap[port]; ok {
			po.OwnerType = "nginx"
			po.OwnerName = "nginx"
			po.Target = strings.Join(names, ", ")
		} else if proc == "docker-proxy" || proc == "dockerd" {
			po.OwnerType = "docker"
			po.OwnerName = proc
			po.Target = "no container binding matched"
		} else if proc != "" {
			po.OwnerType = "process"
			po.OwnerName = proc
		}
		info.PortOwners = append(info.PortOwners, po)
	}
	for _, p := range slices.Sorted(maps.Keys(natPorts)) {
		c := natPorts[p]
		info.PortOwners = append(info.PortOwners, PortOwner{Port: p, OwnerType: "container", OwnerName: c.Name, Target: c.Image})
	}

	// ── Catalog cross-reference (in-memory) ──
	// Inventory was already collected in the parallel block above.
	// captureAgents + captureServices intersect it with the catalogs;
	// no extra SSH work happens here.
	var agentPortClaims map[int]bool
	info.Agents, agentPortClaims = captureAgents(hostInv, dockerHostPorts)
	agentNames := make(map[string]bool, len(info.Agents))
	for _, a := range info.Agents {
		agentNames[a.Name] = true
	}
	info.ServiceInventory = captureServices(hostInv, info.ParsedContainers, agentNames, agentPortClaims)
	info.ServiceInventory = append(info.ServiceInventory, captureAppServers(client, sudoPassword, procDetails, hostInv.ContainerPIDs)...)
	// Kong nodes the web probe reached own their listeners (before the
	// port-owner back-fill below, which reads ServiceInventory's ports).
	claimKongPorts(info)

	// Back-fill PortOwners with agent and service attribution. `ss -tlnp`
	// only emits a process column when the scanning user can see the
	// owning process — which fails when the workload runs as a dedicated
	// user (zabbix on :10050, postgres on :5432, mongodb on :27017, …).
	// The agent and service catalogs already cross-reference SignaturePorts
	// against the host's listen set, so we use those records to label the
	// chips in the Listening Ports panel. Existing attribution
	// (container / nginx / docker-proxy) wins; we only fill in the gaps.
	agentByPort := map[int]*Agent{}
	for i := range info.Agents {
		a := &info.Agents[i]
		for _, p := range a.Ports {
			if _, claimed := agentByPort[p]; !claimed {
				agentByPort[p] = a
			}
		}
	}
	serviceByPort := map[int]*DiscoveredService{}
	for i := range info.ServiceInventory {
		s := &info.ServiceInventory[i]
		for _, p := range s.Ports {
			if _, claimed := serviceByPort[p]; !claimed {
				serviceByPort[p] = s
			}
		}
	}
	for i := range info.PortOwners {
		po := &info.PortOwners[i]
		if po.OwnerType != "" && po.OwnerType != "process" {
			continue
		}
		if po.OwnerName != "" && po.Process != "" {
			continue
		}
		// Agent attribution takes precedence (catalogs are curated
		// disjoint, but if both ever match the agent label is more
		// useful: "Zabbix Agent 2" > generic "PostgreSQL").
		if a, ok := agentByPort[po.Port]; ok {
			po.OwnerType = "agent"
			po.OwnerName = a.Label
			if a.Vendor != "" {
				po.Target = a.Vendor
			}
			continue
		}
		if s, ok := serviceByPort[po.Port]; ok {
			po.OwnerType = "service"
			po.OwnerName = s.Label
			if s.Vendor != "" {
				po.Target = s.Vendor
			}
		}
	}

	// ── Final pass: derive the idle-VM heuristic from everything above ──
	// Runs after agents, services, containers, last_logins, and remote_users
	// are all populated so the rules can read them in their final shape.
	info.Profile = computeHostProfile(info, time.Now())

	if info.CPU == " vCPU" {
		info.CPU = ""
	}
	if info.SwapTotal == "0B" || info.SwapTotal == "" {
		info.SwapTotal = ""
		info.SwapUsed = ""
	}
	if warnFlags["remote_dev_null_permission"] {
		info.Warnings = append(info.Warnings, "Remote host returned '/dev/null: Permission denied' while collecting metrics. Resource values may be incomplete.")
	}
	if warnFlags["docker_permission_denied"] {
		info.Warnings = append(info.Warnings, "Docker requires sudo and passwordless sudo is not configured. Container data could not be collected.")
	} else if warnFlags["docker_requires_sudo"] {
		info.Warnings = append(info.Warnings, "Docker requires sudo to run. Container data was collected via sudo -n. Consider adding the user to the docker group.")
	}
	info.ContainersKnown = !warnFlags["docker_unreadable"]

	// Config-file secrets (credsources.go): root-only, job-mode-only, after the
	// probes it draws its paths from (web docroots, cron scripts, process cwds).
	// service.RecordScanSecrets vaults the values and keeps only tokens + field
	// names in the stored scan; CredHits (plaintext) never serializes.
	credRoots, cronScripts, keyFiles, credJars := credProbeInputs(info)
	credFiles := append(append([]string{}, cronScripts...), keyFiles...)
	if cf, scanned := collectCredSources(client, sudoPassword, credRoots, credFiles, credJars); scanned {
		info.CredHits = detectCreds(cf, sliceSet(cronScripts), sliceSet(keyFiles))
		info.CredSourcesScanned = true
	}
	// Last, so every probe above is counted.
	if w := stateOf(client).incompleteWarning(); w != "" {
		info.Warnings = append(info.Warnings, w)
	}
	return info, nil
}

// dockerPortRange is a single host→container mapping parsed from the
// `Ports` column of `docker ps`. Ports can be ranges (8080-8085->80-85).
type dockerPortRange struct {
	hostStart, hostEnd int
	contStart, contEnd int
	proto              string
}

// parseDockerPortBindings extracts every host port (or range) that a
// container has published, given the raw `Ports` column from `docker ps`.
// Examples it handles:
//
//	0.0.0.0:8080->80/tcp
//	0.0.0.0:8080->80/tcp, :::8080->80/tcp
//	0.0.0.0:8080-8085->80-85/tcp
//
// Entries without a host binding (e.g. pure internal exposes) are ignored.
func parseDockerPortBindings(raw string) []dockerPortRange {
	var out []dockerPortRange
	if raw == "" {
		return out
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		arrowIdx := strings.Index(part, "->")
		if arrowIdx < 0 {
			continue
		}
		left := part[:arrowIdx]
		right := part[arrowIdx+2:]
		// Left side: "<ip>:<port>" or "<ip>:<start>-<end>"
		colon := strings.LastIndex(left, ":")
		if colon < 0 {
			continue
		}
		hostSpec := left[colon+1:]
		hs, he := parsePortRange(hostSpec)
		if hs == 0 {
			continue
		}
		// Right side: "<port>/<proto>" or "<start>-<end>/<proto>"
		slash := strings.LastIndex(right, "/")
		proto := ""
		contSpec := right
		if slash >= 0 {
			contSpec = right[:slash]
			proto = right[slash+1:]
		}
		cs, ce := parsePortRange(contSpec)
		out = append(out, dockerPortRange{
			hostStart: hs, hostEnd: he,
			contStart: cs, contEnd: ce,
			proto: proto,
		})
	}
	return out
}

// dockerHostPortMap indexes every host port a container publishes back to that
// container. Shared by port-owner annotation and by service detection, which
// uses it to tell a container's published listener from a host daemon's.
func dockerHostPortMap(containers []ContainerInfo) map[int]*ContainerInfo {
	out := map[int]*ContainerInfo{}
	for i := range containers {
		c := &containers[i]
		for _, pair := range parseDockerPortBindings(c.Ports) {
			for p := pair.hostStart; p <= pair.hostEnd; p++ {
				out[p] = c
			}
		}
	}
	return out
}

func parsePortRange(s string) (int, int) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0
	}
	if dash := strings.Index(s, "-"); dash > 0 {
		a, err1 := strconv.Atoi(s[:dash])
		b, err2 := strconv.Atoi(s[dash+1:])
		if err1 == nil && err2 == nil && a <= b {
			return a, b
		}
		return 0, 0
	}
	p, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0
	}
	return p, p
}

// shellEscape wraps an identifier in single quotes for safe inclusion in a
// shell command. Used for usernames passed to `passwd -S` — they should never
// contain quotes, but we don't want a malformed entry in /etc/passwd to be
// able to inject a command.
func shellEscape(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// scanSSHAuthPolicy queries the remote host's effective sshd config and
// returns the auth-related directives. It tries (in order):
//  1. `sshd -T` unprivileged — works on some hosts where the binary is
//     readable or running as the current user matches sshd's run user.
//  2. `sudo -S sshd -T` — root resolves the config the way the daemon does,
//     including Match overrides.
//  3. `cat /etc/ssh/sshd_config` (+ Includes) — last-resort, picks up only
//     the explicit values; defaults are not filled in.
//
// Returns nil only if all three fall through with empty output.
func scanSSHAuthPolicy(client *ssh.Client, sudoPassword string) *SSHAuthPolicy {
	var raw, source string

	// All non-sudo attempts are batched into one SSH session — earlier
	// versions paid 3 SSH round trips (and the per-session PAM overhead
	// some hosts have, which can be 5+ seconds each). Each branch emits
	// a `###SRC:<tag>###` sentinel line so the Go side can attribute
	// the source without re-running anything.
	const (
		srcSshdT      = "###SRC:sshd-T###"
		srcSshdTSudoN = "###SRC:sshd-T-sudon###"
		srcConfig     = "###SRC:config###"
	)
	combined := runCmd(client,
		`out=$(sshd -T 2>/dev/null); if [ -n "$out" ]; then echo '`+srcSshdT+`'; echo "$out"; exit 0; fi; `+
			`out=$(sudo -n sshd -T 2>/dev/null); if [ -n "$out" ]; then echo '`+srcSshdTSudoN+`'; echo "$out"; exit 0; fi; `+
			`echo '`+srcConfig+`'; `+
			`for f in /etc/ssh/sshd_config.d/*.conf /etc/ssh/sshd_config; do [ -r "$f" ] && cat "$f"; done 2>/dev/null`)
	switch {
	case strings.HasPrefix(combined, srcSshdT):
		raw = strings.TrimSpace(strings.TrimPrefix(combined, srcSshdT))
		source = "sshd -T"
	case strings.HasPrefix(combined, srcSshdTSudoN):
		raw = strings.TrimSpace(strings.TrimPrefix(combined, srcSshdTSudoN))
		source = "sshd -T (sudo)"
	case strings.HasPrefix(combined, srcConfig):
		raw = strings.TrimSpace(strings.TrimPrefix(combined, srcConfig))
		source = "sshd_config"
	}
	// Privileged attempt as a last resort, only when we have a valid
	// sudo password (skipped otherwise — runSudoCmd short-circuits on
	// empty password to avoid PAM faildelay).
	if raw == "" && sudoPassword != "" {
		if out, err := runSudoCmd(client, sudoPassword, "sshd -T 2>/dev/null"); err == nil && strings.TrimSpace(out) != "" {
			raw = out
			source = "sshd -T (sudo)"
		}
	}
	if raw == "" {
		return nil
	}

	policy := &SSHAuthPolicy{Source: source}
	// Track whether we've already consumed a directive — sshd_config follows
	// "first occurrence wins", so the *first* line is authoritative when
	// reading the raw config. `sshd -T` already collapses to the effective
	// value, so for that source the first/last distinction doesn't matter.
	seen := map[string]bool{}
	setOnce := func(key, value string) {
		if seen[key] || strings.TrimSpace(value) == "" {
			return
		}
		seen[key] = true
		switch key {
		case "passwordauthentication":
			policy.PasswordAuth = strings.ToLower(value)
		case "kbdinteractiveauthentication", "challengeresponseauthentication":
			// Aliases — keep whichever we see first.
			if policy.KbdInteractiveAuth == "" {
				policy.KbdInteractiveAuth = strings.ToLower(value)
			}
		case "usepam":
			policy.UsePAM = strings.ToLower(value)
		case "permitrootlogin":
			policy.PermitRootLogin = strings.ToLower(value)
		case "pubkeyauthentication":
			policy.PubkeyAuth = strings.ToLower(value)
		case "authenticationmethods":
			policy.AuthenticationMethods = value
		case "allowusers":
			policy.AllowUsers = strings.Fields(value)
		case "allowgroups":
			policy.AllowGroups = strings.Fields(value)
		case "denyusers":
			policy.DenyUsers = strings.Fields(value)
		case "denygroups":
			policy.DenyGroups = strings.Fields(value)
		}
	}

	// Skip directives inside `Match` blocks — they're conditional on the
	// connecting user/host/address and would mislead the global summary.
	// `sshd -T` without `-C` already excludes them, but raw sshd_config
	// includes them verbatim.
	inMatch := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Strip trailing comments. sshd_config doesn't allow inline `#`
		// inside quoted strings; for the few directives we care about
		// none use quotes, so a naive split is safe.
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
			if line == "" {
				continue
			}
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "match ") {
			inMatch = true
			continue
		}
		if inMatch {
			// A line starting with a non-indented directive that isn't
			// `match` ends the previous Match block in `sshd -T` output;
			// in raw config, Match blocks extend to EOF or another Match.
			// We can't reliably detect the end without more state, so we
			// remain conservative and ignore directives until another
			// `Match` or EOF is hit. This is fine: the global summary is
			// still useful, and per-user policy can be derived from the
			// AllowUsers/AllowGroups lists we already captured.
			if strings.HasPrefix(lower, "match ") {
				continue
			}
			if source == "sshd -T" || source == "sshd -T (sudo)" {
				// `sshd -T` without `-C` doesn't emit Match-conditional
				// values, so anything we see here is global. Reset.
				inMatch = false
			} else {
				continue
			}
		}
		// Split on first whitespace run.
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		value := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		setOnce(key, value)
	}

	// Apply sshd's defaults for directives that weren't explicitly set in a
	// raw sshd_config (where omission means "use compiled-in default").
	// `sshd -T` always emits the effective value, so we only fill defaults
	// when reading the raw file.
	if source == "sshd_config" {
		if policy.PasswordAuth == "" {
			policy.PasswordAuth = "yes"
		}
		if policy.KbdInteractiveAuth == "" {
			policy.KbdInteractiveAuth = "yes"
		}
		if policy.UsePAM == "" {
			policy.UsePAM = "no"
		}
		if policy.PermitRootLogin == "" {
			policy.PermitRootLogin = "prohibit-password"
		}
		if policy.PubkeyAuth == "" {
			policy.PubkeyAuth = "yes"
		}
	}

	// Independently of the policy parser, grep over /etc/ssh/sshd_config and
	// its drop-in fragments to record exactly which file is setting each
	// directive. This is the only way to answer "where did this value come
	// from?" when sshd -T reports a value that doesn't match the main config
	// (typical when cloud-init drops a fragment in /etc/ssh/sshd_config.d/).
	policy.DirectiveSources = scanSSHDirectiveSources(client, sudoPassword)

	return policy
}

// scanSSHDirectiveSources greps the sshd config tree for the directives we
// surface in the UI, returning a map of directive → list of (file, line, value)
// hits. The grep matches case-insensitively and ignores commented lines.
func scanSSHDirectiveSources(client *ssh.Client, sudoPassword string) map[string][]DirectiveSource {
	directives := []string{
		"PasswordAuthentication",
		"KbdInteractiveAuthentication",
		"ChallengeResponseAuthentication",
		"PubkeyAuthentication",
		"UsePAM",
		"PermitRootLogin",
		"AuthenticationMethods",
		"AllowUsers",
		"AllowGroups",
		"DenyUsers",
		"DenyGroups",
	}
	pattern := "^[[:space:]]*(" + strings.Join(directives, "|") + ")[[:space:]]"
	cmd := fmt.Sprintf(
		`grep -EHnir --include='*.conf' --include='sshd_config' '%s' /etc/ssh/sshd_config /etc/ssh/sshd_config.d/ 2>/dev/null`,
		pattern,
	)

	out := runCmd(client, cmd)
	if strings.TrimSpace(out) == "" && sudoPassword != "" {
		// Most files are world-readable, but some hardened distros chmod
		// the drop-in directory to 0700. Retry under sudo.
		if sudoOut, err := runSudoCmd(client, sudoPassword, cmd); err == nil {
			out = sudoOut
		}
	}
	if strings.TrimSpace(out) == "" {
		return nil
	}

	result := map[string][]DirectiveSource{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// grep -Hn output: <file>:<line>:<content>
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		file := parts[0]
		lineNum, convErr := strconv.Atoi(parts[1])
		if convErr != nil {
			continue
		}
		content := strings.TrimSpace(parts[2])
		if strings.HasPrefix(content, "#") {
			continue
		}
		fields := strings.Fields(content)
		if len(fields) < 2 {
			continue
		}
		key := strings.ToLower(fields[0])
		// Aliases: ChallengeResponseAuthentication is the legacy name for
		// KbdInteractiveAuthentication — fold them together.
		if key == "challengeresponseauthentication" {
			key = "kbdinteractiveauthentication"
		}
		value := strings.TrimSpace(strings.TrimPrefix(content, fields[0]))
		result[key] = append(result[key], DirectiveSource{
			File:  file,
			Line:  lineNum,
			Value: value,
		})
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

