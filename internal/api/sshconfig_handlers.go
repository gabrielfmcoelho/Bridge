package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/gabrielfmcoelho/ssh-config-manager/internal/auth"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/database"
	gitlabclient "github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/gitlab"
	grafanaclient "github.com/gabrielfmcoelho/ssh-config-manager/internal/integrations/grafana"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/models"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/service"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshconfig"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshkeys"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshsetup"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/sshtest"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/store"
	"github.com/gabrielfmcoelho/ssh-config-manager/internal/vault"
)

// validLinuxUsername matches POSIX portable usernames: starts with lowercase
// letter or underscore, followed by up to 31 lowercase alphanums, hyphens, or
// underscores. This prevents shell metacharacter injection when the name is
// interpolated into remote commands.
var validLinuxUsername = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// validSSHPubKeyPrefix matches the type prefix of an OpenSSH public key line.
var validSSHPubKeyPrefix = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp256|ecdsa-sha2-nistp384|ecdsa-sha2-nistp521|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com)\s+[A-Za-z0-9+/=]+`)

type sshHandlers struct {
	db         *database.DB
	configPath string
	// osHostRunner replaces the SSH work of an OS update run (tests).
	osHostRunner hostRunner
}

func (h *sshHandlers) logOperation(r *http.Request, hostID int64, opType string, method *string, status string, output string) {
	user := auth.UserFromContext(r.Context())
	if user == nil {
		return
	}
	ol := &models.OperationLog{
		HostID:        hostID,
		UserID:        user.ID,
		OperationType: opType,
		AuthMethod:    method,
		Status:        status,
		Output:        output,
	}
	if err := store.NewOperationLogRepo(h.db.SQL).Create(r.Context(), ol); err != nil {
		log.Printf("[ssh] failed to log operation: %v", err)
	}
}

// requireHost loads a host by slug from the request path. Returns nil and
// writes an HTTP error if not found.
func (h *sshHandlers) requireHost(w http.ResponseWriter, r *http.Request) *models.Host {
	slug := r.PathValue("slug")
	host, err := store.NewHostRepo(h.db.SQL).GetBySlug(r.Context(), slug)
	if err != nil || host == nil {
		jsonError(w, http.StatusNotFound, "host not found")
		return nil
	}
	return host
}

// requireUser returns the host's configured SSH user, or writes an HTTP error.
func (h *sshHandlers) requireUser(w http.ResponseWriter, host *models.Host) string {
	if host.User == "" {
		jsonError(w, http.StatusBadRequest, "host has no user configured")
		return ""
	}
	return host.User
}

// resolveAuth builds an Auth for the given method (service.ResolveSSHAuth).
// Returns the resolved method name and Auth, or writes an HTTP error and
// returns false: 400 for the host's own settings, 500 otherwise.
func (h *sshHandlers) resolveAuth(w http.ResponseWriter, host *models.Host, method string) (string, sshtest.Auth, bool) {
	m, auth, err := service.ResolveSSHAuth(context.Background(), h.db, host, method)
	var cfgErr *service.SSHConfigError
	if errors.As(err, &cfgErr) {
		jsonError(w, http.StatusBadRequest, cfgErr.Msg)
		return "", sshtest.Auth{}, false
	}
	if err != nil {
		jsonError(w, http.StatusInternalServerError, "failed to decrypt password")
		return "", sshtest.Auth{}, false
	}
	return m, auth, true
}

// dial opens an SSH connection using the resolved auth. Returns the client or
// writes an HTTP error and returns nil.
func (h *sshHandlers) dial(w http.ResponseWriter, host *models.Host, user string, auth sshtest.Auth) *ssh.Client {
	client, err := service.DialHost(context.Background(), h.db, host, user, auth)
	if err != nil {
		jsonError(w, http.StatusBadGateway, "SSH connect: "+err.Error())
		return nil
	}
	return client
}

// handlePreviewConfig renders the SSH config that would be generated.
//
//	@Summary		Preview the generated SSH config
//	@Description	Any role. Body is {"content": string}.
//	@Tags			ssh
//	@Produce		json
//	@Success		200	{object}	map[string]string
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/preview-config [get]
func (h *sshHandlers) handlePreviewConfig(w http.ResponseWriter, r *http.Request) {
	hosts, err := store.NewHostRepo(h.db.SQL).ListForSSHConfig(r.Context())
	if err != nil {
		jsonServerError(w, r, "failed to load hosts", err)
		return
	}

	entries := hostsToEntries(hosts)
	content := sshconfig.RenderConfig(entries)

	jsonOK(w, map[string]string{"content": content})
}

// handleGenerateConfig writes the SSH config file from DB data.
//
//	@Summary		Write the SSH config file
//	@Description	Editor+. Renders every host into the server's config path. Body is {"status": "generated", "host_count", "path"}.
//	@Tags			ssh
//	@Produce		json
//	@Success		200	{object}	map[string]interface{}
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/generate-config [post]
func (h *sshHandlers) handleGenerateConfig(w http.ResponseWriter, r *http.Request) {
	hosts, err := store.NewHostRepo(h.db.SQL).ListForSSHConfig(r.Context())
	if err != nil {
		jsonServerError(w, r, "failed to load hosts", err)
		return
	}

	entries := hostsToEntries(hosts)
	if err := sshconfig.WriteFile(h.configPath, entries); err != nil {
		jsonServerError(w, r, "failed to write config: "+err.Error(), err)
		return
	}

	jsonOK(w, map[string]any{
		"status":     "generated",
		"host_count": len(entries),
		"path":       h.configPath,
	})
}

// sshTestConnectionRequest is the test body: auth method and whether to capture VM specs.
type sshTestConnectionRequest struct {
	Method  string `json:"method"`  // "password" or "key"
	Capture bool   `json:"capture"` // capture VM specs
}

// handleTestConnection tests SSH connectivity to a host.
//
//	@Summary		Test SSH to a host
//	@Description	Editor+. method is "password" or "key" (auto-picked when empty); capture also scans VM specs. A failed connection is 200 with success false.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string						true	"Host slug"
//	@Param			body	body		sshTestConnectionRequest	true	"Auth method and capture flag"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/test/{slug} [post]
func (h *sshHandlers) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	var req sshTestConnectionRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}

	method, authn, ok := h.resolveAuth(w, host, req.Method)
	if !ok {
		return
	}
	var userID int64
	if u := auth.UserFromContext(r.Context()); u != nil {
		userID = u.ID
	}

	// Dial inline (don't use h.dial helper) so we can persist
	// "failed" test status to the DB on connection failures. The helper
	// returns 502 without touching the DB, which leaves rows stuck as
	// "untested" forever even though the user clearly attempted a scan.
	// A changed host key fails here too (service.HostKeyChangedError).
	client, err := service.DialHost(r.Context(), h.db, host, user, authn)
	if err != nil {
		h.noteTest(r.Context(), host, method, userID, err)
		jsonOK(w, map[string]any{"success": false, "error": "SSH connect: " + err.Error()})
		return
	}
	defer client.Close()

	var vmInfo *sshtest.VMInfo
	if req.Capture {
		vmInfo, err = sshtest.TestCapture(client, authn.Password(), sshtest.CaptureSync)
	} else {
		err = sshtest.Test(client)
	}
	// Saved here: recordScan writes the host only when its specs change.
	h.noteTest(r.Context(), host, method, userID, err)
	if err != nil {
		jsonOK(w, map[string]any{"success": false, "error": err.Error()})
		return
	}
	result := map[string]any{"success": true}
	if vmInfo != nil {
		result["vm_info"] = vmInfo
		h.recordScan(r.Context(), host, vmInfo, result)
	}
	jsonOK(w, result)
}

// sshFixDevNullRequest is the fix-dev-null body: optional auth method.
type sshFixDevNullRequest struct {
	Method string `json:"method"`
}

// handleFixDevNull attempts to repair /dev/null permissions on remote host.
//
//	@Summary		Repair /dev/null on a host
//	@Description	Editor+. A failed repair is 200 with success false and the command output.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string					true	"Host slug"
//	@Param			body	body		sshFixDevNullRequest	true	"Optional auth method"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/fix-dev-null/{slug} [post]
func (h *sshHandlers) handleFixDevNull(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	var req sshFixDevNullRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}

	method, auth, ok := h.resolveAuth(w, host, strings.TrimSpace(req.Method))
	if !ok {
		return
	}
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	output, fixErr := sshtest.FixDevNull(client)
	if fixErr != nil {
		h.logOperation(r, host.ID, "fix-dev-null", &method, "failed", fixErr.Error()+"\n"+output)
		jsonOK(w, map[string]any{"success": false, "error": fixErr.Error(), "output": output})
		return
	}

	h.logOperation(r, host.ID, "fix-dev-null", &method, "success", output)
	jsonOK(w, map[string]any{"success": true, "method": method, "output": output, "message": "Remote /dev/null was validated and is now in expected state."})
}

// handleDockerLogsInspect runs the read-only docker log inspection: log
// driver, daemon.json policy, per-container log file sizes, rotation
// risk verdict. No host changes — pure observation.
//
//	@Summary		Inspect a host's Docker log usage
//	@Description	Editor+. Also raises or clears the host's docker-logs alert. A failure is 200 with success false.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug	path		string	true	"Host slug"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/docker-logs/{slug} [post]
func (h *sshHandlers) handleDockerLogsInspect(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}
	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	report, err := sshtest.CaptureDockerLogs(client, auth.Password())
	if err != nil {
		h.logOperation(r, host.ID, "docker-logs-inspect", &method, "failed", err.Error())
		jsonOK(w, map[string]any{"success": false, "error": err.Error()})
		return
	}
	h.logOperation(r, host.ID, "docker-logs-inspect", &method, "success",
		fmt.Sprintf("driver=%s rotation=%t containers=%d unbounded=%d total=%dB risk=%s",
			report.LogDriver, report.RotationConfigured, len(report.Containers),
			report.UnboundedContainers, report.TotalLogBytes, report.RiskLevel))

	// Persist findings as a deduplicated host alert. The (external_source,
	// external_id) pair makes a re-run for the same host UPDATE the
	// existing row rather than spawning duplicates — operators see a
	// stable alert per host that refreshes when state changes.
	// risk=ok auto-resolves any prior alert for this host.
	syncDockerLogsAlert(h.db.SQL, host.ID, report)

	jsonOK(w, map[string]any{"success": true, "method": method, "report": report})
}

// dockerLogsAlertExternalSource keys docker-logs audit alerts so the bulk
// list / GetExternalHostAlert lookup can find them. Per-host uniqueness
// comes from external_id = host slug.
const dockerLogsAlertExternalSource = "docker-logs-audit"

// syncDockerLogsAlert mirrors the audit verdict into the host_alerts
// table: upserts an auto alert when the host is at risk, resolves the
// existing alert when the host is clean. Errors are logged but don't
// fail the operation — the report is still returned to the caller.
func syncDockerLogsAlert(db *sql.DB, hostID int64, report *sshtest.DockerLogsReport) {
	externalID := strconv.FormatInt(hostID, 10)
	switch report.RiskLevel {
	case "warning", "critical":
		level := report.RiskLevel
		// Build a short message + a richer description. The message is
		// what shows up on the host card / alert badge; the description
		// (multi-line) is what the alert detail panel renders.
		message := dockerLogsAlertMessage(report)
		description := dockerLogsAlertDescription(report)
		alert := &models.HostAlert{
			HostID:         hostID,
			Type:           "docker_logs_disk_leak",
			Level:          level,
			Message:        message,
			Description:    description,
			Source:         "auto",
			Status:         "active",
			ExternalSource: dockerLogsAlertExternalSource,
			ExternalID:     externalID,
		}
		if _, err := store.NewHostAlertRepo(db).UpsertExternal(context.Background(), alert); err != nil {
			log.Printf("[docker-logs] upsert alert host=%d failed: %v", hostID, err)
		}
	default: // "ok" or unknown
		existing, err := store.NewHostAlertRepo(db).GetExternal(context.Background(), dockerLogsAlertExternalSource, externalID)
		if err != nil {
			log.Printf("[docker-logs] lookup existing alert host=%d failed: %v", hostID, err)
			return
		}
		if existing != nil && existing.Status == "active" {
			if rerr := store.NewHostAlertRepo(db).Resolve(context.Background(), existing.ID); rerr != nil {
				log.Printf("[docker-logs] auto-resolve alert id=%d host=%d failed: %v", existing.ID, hostID, rerr)
			}
		}
	}
}

// dockerLogsAlertMessage produces the one-liner shown on the host card.
// Picks the most actionable framing depending on risk severity.
func dockerLogsAlertMessage(r *sshtest.DockerLogsReport) string {
	human := humanizeBytesAPI(r.TotalLogBytes)
	if r.RiskLevel == "critical" {
		return fmt.Sprintf("Docker logs at risk: %s across %d unbounded containers (no rotation)", human, r.UnboundedContainers)
	}
	if r.UnboundedContainers > 0 {
		return fmt.Sprintf("%d Docker container(s) without log rotation (%s total)", r.UnboundedContainers, human)
	}
	return fmt.Sprintf("Docker daemon has no rotation policy (%s currently in container logs)", human)
}

// dockerLogsAlertDescription is the multi-line breakdown shown when the
// operator opens the alert. We surface the top 5 offenders by size so
// the fix path is obvious without needing to re-run the inspect.
func dockerLogsAlertDescription(r *sshtest.DockerLogsReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Total docker log size: %s\n", humanizeBytesAPI(r.TotalLogBytes))
	fmt.Fprintf(&b, "Largest container log: %s\n", humanizeBytesAPI(r.LargestLogBytes))
	fmt.Fprintf(&b, "Containers without rotation: %d / %d\n", r.UnboundedContainers, len(r.Containers))
	fmt.Fprintf(&b, "Daemon log driver: %s\n", r.LogDriver)
	fmt.Fprintf(&b, "Rotation configured at daemon: %t\n", r.RotationConfigured)
	if r.Recommendation != "" {
		fmt.Fprintf(&b, "\nRecommendation: %s\n", r.Recommendation)
	}
	if len(r.Containers) > 0 {
		b.WriteString("\nTop offenders (by log size):\n")
		limit := 5
		if len(r.Containers) < limit {
			limit = len(r.Containers)
		}
		for i := 0; i < limit; i++ {
			c := r.Containers[i]
			rotMark := "✗ no rotation"
			if c.HasRotation {
				rotMark = "✓ rotated"
			}
			fmt.Fprintf(&b, "  • %s — %s (%s) %s\n", c.Name, humanizeBytesAPI(c.SizeBytes), c.Image, rotMark)
		}
	}
	return strings.TrimSpace(b.String())
}

// humanizeBytesAPI mirrors the frontend humanizer (binary units) so the
// numbers in alerts match what the UI shows for the same report.
func humanizeBytesAPI(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	const unit = 1024.0
	div, exp := unit, 0
	for v := float64(n) / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	suffix := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}[exp]
	return fmt.Sprintf("%.1f %s", float64(n)/div, suffix)
}

// sshDockerLogsRotationRequest is the log-rotation policy to write into daemon.json.
type sshDockerLogsRotationRequest struct {
	MaxSize string `json:"max_size"`
	MaxFile int    `json:"max_file"`
	Driver  string `json:"driver"`
}

// handleDockerLogsApplyRotation writes the recommended log-rotation policy
// to /etc/docker/daemon.json and reloads the daemon. Requires admin role
// because it modifies daemon configuration; sudo password must be on
// file (this is purely a host-mutation operation).
//
//	@Summary		Apply Docker log rotation
//	@Description	Admin. Merges the policy into /etc/docker/daemon.json and reloads Docker; needs the host's stored password.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string							true	"Host slug"
//	@Param			body	body		sshDockerLogsRotationRequest	true	"Rotation policy"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/docker-logs-rotation/{slug} [post]
func (h *sshHandlers) handleDockerLogsApplyRotation(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	var req sshDockerLogsRotationRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}

	password, ok, decErr := vault.HostGetPassword(r.Context(), h.db, host.ID)
	if decErr != nil {
		jsonServerError(w, r, "failed to decrypt password", decErr)
		return
	}
	if !ok {
		if password = sudoSecret(host, ""); password == "" {
			jsonError(w, http.StatusBadRequest, "host has no stored password — required to elevate for /etc/docker/daemon.json write")
			return
		}
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	merged, msg, err := sshtest.DockerLogsApplyRotation(client, password, sshtest.DockerLogsRotationOptions{
		MaxSize: req.MaxSize,
		MaxFile: req.MaxFile,
		Driver:  req.Driver,
	})
	if err != nil {
		h.logOperation(r, host.ID, "docker-logs-apply-rotation", &method, "failed", err.Error())
		jsonOK(w, map[string]any{"success": false, "error": err.Error(), "daemon_json": merged})
		return
	}
	h.logOperation(r, host.ID, "docker-logs-apply-rotation", &method, "success", msg)
	jsonOK(w, map[string]any{"success": true, "method": method, "message": msg, "daemon_json": merged})
}

// sshSetupKeyRequest is the setup-key body: login credentials and key mode.
type sshSetupKeyRequest struct {
	User             string `json:"user"`
	Password         string `json:"password"`
	UseSavedPassword bool   `json:"use_saved_password"`
	Mode             string `json:"mode"` // "generate" or "existing"
	ExistingKeyPath  string `json:"existing_key_path"`
}

// handleSetupKey sets up an SSH key for a host.
//
//	@Summary		Install an SSH key on a host
//	@Description	Editor+. mode "generate" makes a new key; "existing" installs the host's vault key (the linked shared key, else its own), or existing_key_path when given.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string				true	"Host slug"
//	@Param			body	body		sshSetupKeyRequest	true	"Credentials and key mode"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/setup-key/{slug} [post]
func (h *sshHandlers) handleSetupKey(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	host, err := store.NewHostRepo(h.db.SQL).GetBySlug(r.Context(), slug)
	if err != nil || host == nil {
		jsonError(w, http.StatusNotFound, "host not found")
		return
	}

	var req sshSetupKeyRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}

	password := req.Password
	if req.UseSavedPassword && host.HasPassword {
		pw, _, err := vault.HostGetPassword(r.Context(), h.db, host.ID)
		if err != nil {
			jsonServerError(w, r, "failed to decrypt password", err)
			return
		}
		password = pw
	}

	user := req.User
	if user == "" {
		user = host.User
	}
	if user == "" {
		jsonError(w, http.StatusBadRequest, "host has no user configured")
		return
	}

	setupReq := sshsetup.Request{
		Host:            host.OficialSlug,
		Mode:            req.Mode,
		ExistingKeyPath: req.ExistingKeyPath,
	}
	// "existing" with no path installs the host's vault key: the shared key
	// just linked to it (key_secret_id), else its own. Keys never live on disk.
	if req.Mode == "existing" && req.ExistingKeyPath == "" {
		key, ok, err := vault.HostGetSSHKey(r.Context(), h.db, host.ID)
		if err != nil {
			jsonServerError(w, r, "failed to read the host's key", err)
			return
		}
		if !ok || key.PrivateKeyPEM == "" {
			jsonError(w, http.StatusBadRequest, "this host has no key in the vault: link one or generate one")
			return
		}
		setupReq.Key = []byte(key.PrivateKeyPEM)
	}

	// Dial with password auth for the initial key copy
	auth := sshtest.PasswordAuth(password)
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	result, err := sshsetup.Execute(client, setupReq)
	if err != nil {
		method := auth.Method()
		h.logOperation(r, host.ID, "setup-key", &method, "failed", err.Error())
		jsonServerError(w, r, err.Error(), err)
		return
	}

	method := auth.Method()
	h.logOperation(r, host.ID, "setup-key", &method, "success", fmt.Sprintf("mode=%s generated=%v", req.Mode, result.Generated))

	// Flag bookkeeping + vault write. identities_only="yes" forces SSH to
	// use the host's linked key only. key_path is empty — keys live only
	// in the unified vault, never on the filesystem.
	_ = store.NewHostRepo(h.db.SQL).UpdateKeyMeta(r.Context(), host.ID, true, "", "yes")
	// A vault key is already stored; writing it as the host's own would also
	// drop the host's link to a shared key.
	if setupReq.Key == nil {
		if vErr := vault.HostSetSSHKey(r.Context(), h.db, host.ID, actorID(r),
			vault.HostSSHKey{PrivateKeyPEM: string(result.PrivKeyPEM), PublicKey: result.PubKeyLine}); vErr != nil {
			log.Printf("[ssh] setup-key vault write slug=%s: %v", host.OficialSlug, vErr)
		}
	}

	jsonOK(w, map[string]any{
		"success":   true,
		"generated": result.Generated,
	})
}

// handleListKeys returns available SSH keys.
//
//	@Summary		List the server's local SSH keys
//	@Description	Any role.
//	@Tags			ssh
//	@Produce		json
//	@Success		200	{array}		sshkeys.KeyInfo
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/keys [get]
func (h *sshHandlers) handleListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := sshkeys.ListKeys()
	if err != nil {
		jsonServerError(w, r, "failed to list keys", err)
		return
	}
	jsonOK(w, keys)
}

// handleDownloadConfig returns the SSH config as a downloadable file.
//
//	@Summary		Download the generated SSH config
//	@Description	Any role. Served as an attachment named config.
//	@Tags			ssh
//	@Produce		plain
//	@Success		200	{string}	string
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/download-config [get]
func (h *sshHandlers) handleDownloadConfig(w http.ResponseWriter, r *http.Request) {
	hosts, err := store.NewHostRepo(h.db.SQL).ListForSSHConfig(r.Context())
	if err != nil {
		jsonServerError(w, r, "failed to load hosts", err)
		return
	}

	entries := hostsToEntries(hosts)
	content := sshconfig.RenderConfig(entries)

	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Content-Disposition", "attachment; filename=config")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(content))
}

// handleServerInfo returns information about the server running SSHCM.
//
//	@Summary		SSH details of the Bridge server
//	@Description	Any role.
//	@Tags			ssh
//	@Produce		json
//	@Success		200	{object}	map[string]interface{}
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/server-info [get]
func (h *sshHandlers) handleServerInfo(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("USERNAME")
	}
	home, _ := os.UserHomeDir()

	isLocal := false
	remoteAddr := r.RemoteAddr
	if remoteAddr == "127.0.0.1" || remoteAddr == "::1" || remoteAddr == "[::1]" {
		isLocal = true
	}
	// Check X-Forwarded-For as well
	if xff := r.Header.Get("X-Forwarded-For"); xff == "" && isLocal {
		isLocal = true
	}

	jsonOK(w, map[string]any{
		"hostname":    hostname,
		"user":        user,
		"home":        home,
		"config_path": h.configPath,
		"is_local":    isLocal,
		"message":     fmt.Sprintf("SSH operations run from: %s@%s", user, hostname),
	})
}

// sudoSecret is what a root operation elevates with: the host's stored
// password, or sshtest.NoPassword when it has none and its scan found that
// root needs none (hosts.sudo_nopasswd). "" = neither: it cannot elevate.
func sudoSecret(host *models.Host, stored string) string {
	if stored == "" && host.SudoNoPasswd {
		return sshtest.NoPassword
	}
	return stored
}

// sshSetupSudoNopasswdRequest names the remote account to configure.
type sshSetupSudoNopasswdRequest struct {
	Username string `json:"username"` // "" = the SSH login user
}

// handleSetupSudoNopasswd configures passwordless sudo for a user of the
// remote host: the SSH login user, or the one the body names.
//
//	@Summary		Configure NOPASSWD sudo for a user of the host
//	@Description	Admin. username defaults to the SSH login user; any other must exist on the host. Needs root: the host's stored password, or passwordless sudo for the login user. A failure is 200 with success false.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string						true	"Host slug"
//	@Param			body	body		sshSetupSudoNopasswdRequest	false	"User to configure"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/setup-sudo-nopasswd/{slug} [post]
func (h *sshHandlers) handleSetupSudoNopasswd(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	// No body at all is the batch run: the login user on every host.
	var req sshSetupSudoNopasswdRequest
	if err := decodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	target := strings.TrimSpace(req.Username)
	if target == "" {
		target = user
	}
	// The name goes into a root shell script and a sudoers rule.
	if target != user && !validLinuxUsername.MatchString(target) {
		jsonError(w, http.StatusBadRequest, "invalid username: must be 1-32 lowercase alphanumeric characters, hyphens, or underscores, starting with a letter or underscore")
		return
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	password := sudoSecret(host, auth.Password())
	if password == "" {
		jsonError(w, http.StatusBadRequest, "stored password required for sudo -S")
		return
	}

	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	output, setupErr := sshtest.SetupSudoNopasswd(client, user, target, password)
	if setupErr != nil {
		h.logOperation(r, host.ID, "setup-sudo-nopasswd", &method, "failed", setupErr.Error()+"\n"+output)
		jsonOK(w, map[string]any{"success": false, "error": setupErr.Error(), "output": output, "user_missing": errors.Is(setupErr, sshtest.ErrUserMissing)})
		return
	}

	h.logOperation(r, host.ID, "setup-sudo-nopasswd", &method, "success", output)
	jsonOK(w, map[string]any{"success": true, "output": output, "message": "NOPASSWD sudo configured for " + target})
}

// sshCreateRemoteUserRequest is the new remote account and the public key to authorize.
type sshCreateRemoteUserRequest struct {
	Username    string `json:"username"`
	PubKey      string `json:"pub_key"`
	KeySecretID int64  `json:"key_secret_id"` // vault key; its public half is installed
	SSHKeyID    int64  `json:"ssh_key_id"`    // pre-v91 clients
	Force       bool   `json:"force"`
}

// handleCreateRemoteUser creates a new user on the remote host with an authorized
// SSH key and passwordless sudo.
//
//	@Summary		Create a sudo user on a host
//	@Description	Admin. Installs pub_key (or the public half of vault key key_secret_id) and NOPASSWD sudo. Needs the host's stored password. A failure is 200 with success false.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string						true	"Host slug"
//	@Param			body	body		sshCreateRemoteUserRequest	true	"Username and key"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/create-remote-user/{slug} [post]
func (h *sshHandlers) handleCreateRemoteUser(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}

	var req sshCreateRemoteUserRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	keySecretID, ok := resolveKeySecret(w, r, h.db, req.KeySecretID, req.SSHKeyID)
	if !ok {
		return
	}
	// A vault key: the server reads the public half — the browser never needs
	// to fetch the private key for this.
	if keySecretID > 0 && req.PubKey == "" {
		k, err := vault.LoadSharedKey(r.Context(), h.db, keySecretID)
		if err != nil {
			jsonBadRequest(w, r, err.Error(), nil)
			return
		}
		req.PubKey = k.PublicKey
	}
	if req.Username == "" || req.PubKey == "" {
		jsonError(w, http.StatusBadRequest, "username and pub_key (or key_secret_id) are required")
		return
	}
	if !validLinuxUsername.MatchString(req.Username) {
		jsonError(w, http.StatusBadRequest, "invalid username: must be 1-32 lowercase alphanumeric characters, hyphens, or underscores, starting with a letter or underscore")
		return
	}
	if !validSSHPubKeyPrefix.MatchString(req.PubKey) {
		jsonError(w, http.StatusBadRequest, "invalid public key format: must be a valid OpenSSH public key")
		return
	}

	loginUser := h.requireUser(w, host)
	if loginUser == "" {
		return
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	password := sudoSecret(host, auth.Password())
	if password == "" {
		jsonError(w, http.StatusBadRequest, "stored password required for sudo")
		return
	}

	client := h.dial(w, host, loginUser, auth)
	if client == nil {
		return
	}
	defer client.Close()

	output, setupErr := sshtest.CreateRemoteUser(client, password, req.Username, req.PubKey, req.Force)
	if setupErr != nil {
		resp := map[string]any{"success": false, "error": setupErr.Error(), "output": output}
		if errors.Is(setupErr, sshtest.ErrUserExists) {
			resp["user_exists"] = true
		}
		h.logOperation(r, host.ID, "create-remote-user", &method, "failed", setupErr.Error()+"\n"+output)
		jsonOK(w, resp)
		return
	}

	// Record the linkage so the Coolify integration can auto-pick this key
	// when registering/syncing the server. Non-fatal on failure: the remote
	// account was created successfully; only the convenience lookup is lost.
	var keyIDArg *int64
	if keySecretID > 0 {
		keyIDArg = &keySecretID
	}
	if linkErr := store.NewHostRemoteUserRepo(h.db.SQL).CreateOrUpdate(r.Context(), host.ID, req.Username, keyIDArg); linkErr != nil {
		log.Printf("[sshcm] create-remote-user host=%d user=%s link-persist error=%v", host.ID, req.Username, linkErr)
	}

	h.logOperation(r, host.ID, "create-remote-user", &method, "success", output)
	jsonOK(w, map[string]any{"success": true, "output": output, "message": "User " + req.Username + " created with sudo NOPASSWD"})
}

// sshDeleteRemoteUserRequest is the remote account to remove.
type sshDeleteRemoteUserRequest struct {
	Username   string `json:"username"`
	RemoveHome bool   `json:"remove_home"`
}

// handleDeleteRemoteUser removes a non-system user from the remote host and
// cleans up its NOPASSWD sudoers drop-in. Safety rails live in sshtest.
// DeleteRemoteUser (root, UID<1000, and SSH login user are refused).
//
//	@Summary		Delete a user from a host
//	@Description	Admin. root, system users (UID<1000) and the SSH login user are refused. A failure is 200 with success false.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string						true	"Host slug"
//	@Param			body	body		sshDeleteRemoteUserRequest	true	"Username and home removal"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/delete-remote-user/{slug} [post]
func (h *sshHandlers) handleDeleteRemoteUser(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}

	var req sshDeleteRemoteUserRequest
	if err := decodeJSON(r, &req); err != nil {
		jsonBadRequest(w, r, "invalid request body", err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		jsonError(w, http.StatusBadRequest, "username is required")
		return
	}
	if !validLinuxUsername.MatchString(req.Username) {
		jsonError(w, http.StatusBadRequest, "invalid username: must be 1-32 lowercase alphanumeric characters, hyphens, or underscores, starting with a letter or underscore")
		return
	}

	loginUser := h.requireUser(w, host)
	if loginUser == "" {
		return
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	password := sudoSecret(host, auth.Password())
	if password == "" {
		jsonError(w, http.StatusBadRequest, "stored password required for sudo")
		return
	}

	client := h.dial(w, host, loginUser, auth)
	if client == nil {
		return
	}
	defer client.Close()

	output, delErr := sshtest.DeleteRemoteUser(client, password, loginUser, req.Username, req.RemoveHome)
	if delErr != nil {
		resp := map[string]any{"success": false, "error": delErr.Error(), "output": output}
		switch {
		case errors.Is(delErr, sshtest.ErrUserMissing):
			resp["user_missing"] = true
		case errors.Is(delErr, sshtest.ErrUserProtected):
			resp["user_protected"] = true
		}
		h.logOperation(r, host.ID, "delete-remote-user", &method, "failed", delErr.Error()+"\n"+output)
		jsonOK(w, resp)
		return
	}

	if linkErr := store.NewHostRemoteUserRepo(h.db.SQL).Delete(r.Context(), host.ID, req.Username); linkErr != nil {
		log.Printf("[sshcm] delete-remote-user host=%d user=%s link-cleanup error=%v", host.ID, req.Username, linkErr)
	}

	h.logOperation(r, host.ID, "delete-remote-user", &method, "success", output)
	jsonOK(w, map[string]any{"success": true, "output": output, "message": "User " + req.Username + " deleted"})
}

// sshDockerSetupRequest is whether to add the user to the docker group.
type sshDockerSetupRequest struct {
	Fix bool `json:"fix"`
}

// handleDockerSetup checks docker status and optionally adds user to docker group.
//
//	@Summary		Check Docker on a host
//	@Description	Admin. fix adds the host user to the docker group. A failure is 200 with success false.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string					true	"Host slug"
//	@Param			body	body		sshDockerSetupRequest	false	"Whether to fix"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/docker-setup/{slug} [post]
func (h *sshHandlers) handleDockerSetup(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	var req sshDockerSetupRequest
	decodeJSON(r, &req)

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	status, opErr := sshtest.CheckAndFixDockerGroup(client, user, sudoSecret(host, auth.Password()), req.Fix)
	if opErr != nil {
		s := "failed"
		host.DockerGroupStatus = &s
		store.NewHostRepo(h.db.SQL).Update(r.Context(), host)
		h.logOperation(r, host.ID, "docker-setup", &method, "failed", opErr.Error())
		jsonOK(w, map[string]any{"success": false, "error": opErr.Error()})
		return
	}

	var dockerStatus string
	if !status.Installed {
		dockerStatus = "not_installed"
	} else if !status.NeedsSudo {
		dockerStatus = "ok"
	} else if status.GroupFixApplied {
		dockerStatus = "fixed"
	} else if status.UserInGroup {
		dockerStatus = "needs_relogin"
	} else {
		dockerStatus = "needs_sudo"
	}
	host.DockerGroupStatus = &dockerStatus
	store.NewHostRepo(h.db.SQL).Update(r.Context(), host)

	logStatus := "success"
	if status.NeedsSudo && !status.GroupFixApplied {
		logStatus = "info"
	}
	h.logOperation(r, host.ID, "docker-setup", &method, logStatus, status.Message)
	jsonOK(w, map[string]any{"success": true, "status": status})
}

// sshNginxCleanupRequest is whether to purge the host nginx packages.
type sshNginxCleanupRequest struct {
	Purge bool `json:"purge"`
}

// handleNginxCleanup detects and removes non-containerized nginx from a remote host.
//
//	@Summary		Remove host-level nginx
//	@Description	Admin. Detects nginx running outside containers; purge removes it. Needs the host's stored password.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string					true	"Host slug"
//	@Param			body	body		sshNginxCleanupRequest	true	"Whether to purge"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/nginx-cleanup/{slug} [post]
func (h *sshHandlers) handleNginxCleanup(w http.ResponseWriter, r *http.Request) {
	// Recover from any panic to return a proper JSON error.
	defer func() {
		if rv := recover(); rv != nil {
			log.Printf("[ssh] nginx-cleanup panic: %v", rv)
			jsonServerError(w, r, fmt.Sprintf("internal error: %v", rv), fmt.Errorf("panic: %v", rv))
		}
	}()

	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	var req sshNginxCleanupRequest
	if err := decodeJSON(r, &req); err != nil {
		// Body might be empty; purge defaults to false — that's fine.
		req.Purge = false
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	password := sudoSecret(host, auth.Password())
	if password == "" {
		jsonError(w, http.StatusBadRequest, "stored password required for sudo operations")
		return
	}

	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	status, opErr := sshtest.CleanupNginx(client, password, req.Purge)
	if opErr != nil {
		h.logOperation(r, host.ID, "nginx-cleanup", &method, "failed", opErr.Error())
		jsonOK(w, map[string]any{"success": false, "error": opErr.Error()})
		return
	}

	logStatus := "success"
	if !status.Found || status.IsContainer {
		logStatus = "info"
	}
	h.logOperation(r, host.ID, "nginx-cleanup", &method, logStatus, status.Message)
	jsonOK(w, map[string]any{"success": true, "status": status})
}

// handleGrafanaAgentSetup installs and starts grafana-agent on the target host,
// configured to scrape node_exporter locally and remote_write to the Prometheus
// endpoint from Grafana integration settings. Mirrors handleDockerSetup's shape.
//
//	@Summary		Install the Grafana Agent on a host
//	@Description	Admin. Needs the Grafana integration enabled and configured, and the host's stored password.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug	path		string	true	"Host slug"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/grafana-agent-setup/{slug} [post]
func (h *sshHandlers) handleGrafanaAgentSetup(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rv := recover(); rv != nil {
			log.Printf("[ssh] grafana-agent-setup panic: %v", rv)
			jsonServerError(w, r, fmt.Sprintf("internal error: %v", rv), fmt.Errorf("panic: %v", rv))
		}
	}()

	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	// Load Grafana settings and validate the pieces the Agent actually needs.
	settings, err := grafanaclient.LoadSettings(h.db.SQL, h.db.Encryptor)
	if err != nil {
		jsonServerError(w, r, "failed to load grafana settings", err)
		return
	}
	if !settings.Enabled {
		jsonError(w, http.StatusBadRequest, "Grafana integration is disabled in settings")
		return
	}
	if settings.PromRemoteWriteURL == "" {
		jsonError(w, http.StatusBadRequest,
			"Prometheus remote_write URL is not configured — set it in Settings → Integrations → Grafana")
		return
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	password := sudoSecret(host, auth.Password())
	if password == "" {
		jsonError(w, http.StatusBadRequest, "stored password required for agent install (uses sudo)")
		return
	}

	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	script := grafanaclient.RenderInstallScript(grafanaclient.AgentInstallParams{
		HostLabel:           host.OficialSlug,
		RemoteWriteURL:      settings.PromRemoteWriteURL,
		RemoteWriteUsername: settings.PromRemoteWriteUsername,
		RemoteWritePassword: settings.PromRemoteWritePassword,
	})

	output, runErr := sshtest.RunPrivilegedScript(client, password, script)
	if runErr != nil {
		errMsg := runErr.Error()
		if output != "" {
			errMsg = output
		}
		h.logOperation(r, host.ID, "grafana-agent-setup", &method, "failed", errMsg)
		jsonOK(w, map[string]any{"success": false, "error": errMsg, "output": output})
		return
	}

	h.logOperation(r, host.ID, "grafana-agent-setup", &method, "success", output)
	jsonOK(w, map[string]any{
		"success": true,
		"output":  output,
		"message": "grafana-agent installed and running. Metrics labelled host=" + host.OficialSlug + " will appear within ~1 minute.",
	})
}

// handleListRemoteKeys lists SSH keys found on the remote host.
//
//	@Summary		List a host's authorized keys
//	@Description	Editor+. A failure is 200 with success false.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug	path		string	true	"Host slug"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Failure		502		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/list-remote-keys/{slug} [post]
func (h *sshHandlers) handleListRemoteKeys(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	user := h.requireUser(w, host)
	if user == "" {
		return
	}

	method, auth, ok := h.resolveAuth(w, host, "")
	if !ok {
		return
	}
	client := h.dial(w, host, user, auth)
	if client == nil {
		return
	}
	defer client.Close()

	keys, listErr := sshtest.ListRemoteKeys(client)
	if listErr != nil {
		h.logOperation(r, host.ID, "list-remote-keys", &method, "failed", listErr.Error())
		jsonOK(w, map[string]any{"success": false, "error": listErr.Error()})
		return
	}

	if keys == nil {
		keys = []sshtest.RemoteKeyInfo{}
	}
	h.logOperation(r, host.ID, "list-remote-keys", &method, "success", fmt.Sprintf("%d keys found", len(keys)))
	jsonOK(w, map[string]any{"success": true, "keys": keys})
}

// identityFileNameSanitizer strips characters that would be awkward in a
// filename while preserving readability for ssh_keys names the user typed.
var identityFileNameSanitizer = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// resolveIdentityFile builds the ~/.ssh/<name> path the user is expected to
// save the private key at. It matches the host's stored pub key against the
// shared keys in the vault by fingerprint; if no match is found (e.g. a key
// generated directly on the host), it falls back to a slug-based name.
func (h *sshHandlers) resolveIdentityFile(host *models.Host) string {
	fallback := "~/.ssh/id_ed25519_" + identityFileNameSanitizer.ReplaceAllString(host.OficialSlug, "_")

	key, ok, err := vault.HostGetSSHKey(context.Background(), h.db, host.ID)
	if err != nil || !ok || key.PublicKey == "" {
		return fallback
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key.PublicKey))
	if err != nil {
		return fallback
	}
	fp := ssh.FingerprintSHA256(pub)

	names, err := vault.SharedKeyNames(context.Background(), h.db.SQL)
	if err != nil {
		return fallback
	}
	if name := names[fp]; name != "" {
		return "~/.ssh/" + identityFileNameSanitizer.ReplaceAllString(name, "_")
	}
	return fallback
}

// handleHostSSHConfig returns the SSH config snippet for a single host.
//
//	@Summary		SSH config block for one host
//	@Description	Any role. Body is {"config": string}.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug		path		string	true	"Host slug"
//	@Param			include_key	query		bool	false	"Include the IdentityFile line"
//	@Success		200			{object}	map[string]interface{}
//	@Failure		400			{object}	httpx.ErrorResponse
//	@Failure		401			{object}	httpx.ErrorResponse
//	@Failure		404			{object}	httpx.ErrorResponse
//	@Router			/api/ssh/host-config/{slug} [get]
func (h *sshHandlers) handleHostSSHConfig(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	host, err := store.NewHostRepo(h.db.SQL).GetBySlug(r.Context(), slug)
	if err != nil || host == nil {
		jsonError(w, http.StatusNotFound, "host not found")
		return
	}

	includeKey := r.URL.Query().Get("include_key") == "true"

	entry := sshconfig.HostEntry{
		Host:     host.OficialSlug,
		HostName: host.Hostname,
		User:     host.User,
		Port:     host.Port,
	}
	if includeKey && host.HasKey {
		entry.IdentityFile = h.resolveIdentityFile(host)
		entry.IdentitiesOnly = "yes"
	}
	if host.ProxyJump != "" {
		entry.ProxyJump = host.ProxyJump
	}
	if host.ForwardAgent != "" {
		entry.ForwardAgent = host.ForwardAgent
	}

	config := sshconfig.RenderConfig([]sshconfig.HostEntry{entry})
	var pin *hostKeyView
	if key, at, err := store.NewHostRepo(h.db.SQL).SSHHostKey(r.Context(), host.ID); err == nil && key != "" {
		pin = &hostKeyView{PinnedAt: at}
		pin.Fingerprint, pin.KeyType = service.HostKeyFingerprint(key)
	}
	jsonOK(w, map[string]any{"config": config, "host_key": pin})
}

// handleOperationLogs returns operation logs for a host.
//
//	@Summary		A host's SSH operation log
//	@Description	Any role. Newest first.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug	path		string	true	"Host slug"
//	@Param			limit	query		int		false	"Max rows (default 50)"
//	@Success		200		{array}		models.OperationLog
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/operation-logs/{slug} [get]
func (h *sshHandlers) handleOperationLogs(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	host, err := store.NewHostRepo(h.db.SQL).GetBySlug(r.Context(), slug)
	if err != nil || host == nil {
		jsonError(w, http.StatusNotFound, "host not found")
		return
	}

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}

	logs, err := store.NewOperationLogRepo(h.db.SQL).ListByHost(r.Context(), host.ID, limit)
	if err != nil {
		jsonServerError(w, r, "failed to load operation logs", err)
		return
	}
	if logs == nil {
		logs = []models.OperationLog{}
	}
	jsonOK(w, logs)
}

// portCheckResult is the per-port outcome of a TCP connect probe.
type portCheckResult struct {
	Port      int    `json:"port"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// pingResult is the outcome of an ICMP ping probe. ICMP requires extra
// privileges that aren't available everywhere (containers, etc.), so
// Skipped flags the case where the check couldn't run rather than failed.
type pingResult struct {
	OK        bool   `json:"ok"`
	Skipped   bool   `json:"skipped"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
}

// runPing shells out to the system `ping` binary. We don't open raw ICMP
// sockets ourselves because that needs CAP_NET_RAW (or root) — the binary
// is usually setuid and works without elevating the Go process.
func runPing(host string) pingResult {
	bin, err := exec.LookPath("ping")
	if err != nil {
		return pingResult{Skipped: true, Error: "ping binary not available on this server"}
	}
	var args []string
	if runtime.GOOS == "windows" {
		args = []string{"-n", "3", "-w", "2000", host}
	} else {
		args = []string{"-c", "3", "-W", "2", host}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	latency := time.Since(start).Milliseconds()
	output := strings.TrimSpace(string(out))
	if err != nil {
		// `ping` returns non-zero on packet loss; surface as a normal failure
		// rather than a "skipped" so the user sees the failure clearly.
		return pingResult{OK: false, LatencyMS: latency, Output: output, Error: err.Error()}
	}
	return pingResult{OK: true, LatencyMS: latency, Output: output}
}

// runTCPConnect attempts a TCP handshake to host:port within timeout. We
// only need the connect to succeed — anything we'd write would be protocol
// specific (and might confuse the server).
func runTCPConnect(host string, port int, timeout time.Duration) portCheckResult {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return portCheckResult{Port: port, OK: false, LatencyMS: latency, Error: err.Error()}
	}
	_ = conn.Close()
	return portCheckResult{Port: port, OK: true, LatencyMS: latency}
}

// sshNetworkTestRequest is an optional extra TCP port to probe.
type sshNetworkTestRequest struct {
	Port int `json:"port"`
}

// handleNetworkTest probes a host's reachability without using SSH. It
// always pings (best-effort) and TCP-connects to the configured SSH port,
// plus an optional custom port supplied by the caller. This is the
// "is it even on the network" check before debugging SSH itself.
//
//	@Summary		Probe a host's network reachability
//	@Description	Editor+. Ping plus TCP connect to the SSH port and an optional extra port; no SSH. The body is optional.
//	@Tags			ssh
//	@Accept			json
//	@Produce		json
//	@Param			slug	path		string					true	"Host slug"
//	@Param			body	body		sshNetworkTestRequest	false	"Optional extra port"
//	@Success		200		{object}	map[string]interface{}
//	@Failure		400		{object}	httpx.ErrorResponse
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Router			/api/ssh/network-test/{slug} [post]
func (h *sshHandlers) handleNetworkTest(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}

	var req sshNetworkTestRequest
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &req); err != nil {
			jsonBadRequest(w, r, "invalid request body", err)
			return
		}
	}
	if req.Port < 0 || req.Port > 65535 {
		jsonError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}

	hostname := strings.TrimSpace(host.Hostname)
	if hostname == "" {
		jsonError(w, http.StatusBadRequest, "host has no hostname configured")
		return
	}

	ping := runPing(hostname)

	sshPort, err := strconv.Atoi(strings.TrimSpace(host.Port))
	if err != nil || sshPort <= 0 {
		sshPort = 22
	}
	sshTCP := runTCPConnect(hostname, sshPort, 5*time.Second)

	var customTCP *portCheckResult
	if req.Port > 0 && req.Port != sshPort {
		res := runTCPConnect(hostname, req.Port, 5*time.Second)
		customTCP = &res
	}

	// "Success" means at least one probe got through. Pure ICMP success
	// (without any TCP) still counts because it answers "is the box up?".
	success := ping.OK || sshTCP.OK || (customTCP != nil && customTCP.OK)

	// Build a compact log line so operators can scan history quickly.
	var sb strings.Builder
	if ping.Skipped {
		sb.WriteString("ping: skipped")
	} else if ping.OK {
		fmt.Fprintf(&sb, "ping: ok (%dms)", ping.LatencyMS)
	} else {
		fmt.Fprintf(&sb, "ping: failed (%s)", strings.TrimSpace(ping.Error))
	}
	fmt.Fprintf(&sb, "; tcp/%d: ", sshTCP.Port)
	if sshTCP.OK {
		fmt.Fprintf(&sb, "ok (%dms)", sshTCP.LatencyMS)
	} else {
		fmt.Fprintf(&sb, "failed (%s)", strings.TrimSpace(sshTCP.Error))
	}
	if customTCP != nil {
		fmt.Fprintf(&sb, "; tcp/%d: ", customTCP.Port)
		if customTCP.OK {
			fmt.Fprintf(&sb, "ok (%dms)", customTCP.LatencyMS)
		} else {
			fmt.Fprintf(&sb, "failed (%s)", strings.TrimSpace(customTCP.Error))
		}
	}

	logStatus := "success"
	if !success {
		logStatus = "failed"
	}
	h.logOperation(r, host.ID, "network-test", nil, logStatus, sb.String())

	resp := map[string]any{
		"success":  success,
		"hostname": hostname,
		"ping":     ping,
		"ssh_port": sshTCP,
	}
	if customTCP != nil {
		resp["custom_port"] = customTCP
	}
	jsonOK(w, resp)
}

// hostsToEntries converts DB hosts to SSH config HostEntry slice.
func hostsToEntries(hosts []models.Host) []sshconfig.HostEntry {
	entries := make([]sshconfig.HostEntry, len(hosts))
	for i, h := range hosts {
		entries[i] = sshconfig.HostEntry{
			Host:           h.OficialSlug,
			HostName:       h.Hostname,
			User:           h.User,
			Port:           h.Port,
			IdentityFile:   h.KeyPath,
			IdentitiesOnly: h.IdentitiesOnly,
			ProxyJump:      h.ProxyJump,
			ForwardAgent:   h.ForwardAgent,
		}
	}
	return entries
}

// parsePercent extracts a numeric percentage from strings like "45%", "45.2%", "45".
func parsePercent(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// registerRoutes binds the /api/ssh/* operations with their auth policies.
func (h *sshHandlers) registerRoutes(rr routeRegistrar) {
	rr.auth("GET /api/ssh/preview-config", h.handlePreviewConfig)
	rr.role("editor", "POST /api/ssh/generate-config", h.handleGenerateConfig)
	rr.role("editor", "POST /api/ssh/test/{slug}", h.handleTestConnection)
	rr.role("editor", "POST /api/ssh/scans", h.handleStartScan)
	rr.role("editor", "GET /api/ssh/scans", h.handleListScans)
	rr.role("editor", "GET /api/ssh/scans/{id}", h.handleGetScan)
	rr.role("editor", "POST /api/ssh/scans/{id}/cancel", h.handleCancelScan)
	rr.role("editor", "POST /api/ssh/network-test/{slug}", h.handleNetworkTest)
	rr.role("editor", "POST /api/ssh/setup-key/{slug}", h.handleSetupKey)
	rr.role("editor", "POST /api/ssh/fix-dev-null/{slug}", h.handleFixDevNull)
	rr.role("admin", "POST /api/ssh/setup-sudo-nopasswd/{slug}", h.handleSetupSudoNopasswd)
	rr.role("admin", "POST /api/ssh/create-remote-user/{slug}", h.handleCreateRemoteUser)
	rr.role("admin", "POST /api/ssh/delete-remote-user/{slug}", h.handleDeleteRemoteUser)
	rr.auth("GET /api/ssh/keys", h.handleListKeys)
	rr.auth("GET /api/ssh/download-config", h.handleDownloadConfig)
	rr.auth("GET /api/ssh/server-info", h.handleServerInfo)
	rr.auth("GET /api/ssh/operation-logs/{slug}", h.handleOperationLogs)
	rr.role("editor", "POST /api/ssh/list-remote-keys/{slug}", h.handleListRemoteKeys)
	rr.role("admin", "POST /api/ssh/docker-setup/{slug}", h.handleDockerSetup)
	rr.role("editor", "POST /api/ssh/docker-logs/{slug}", h.handleDockerLogsInspect)
	rr.role("admin", "POST /api/ssh/docker-logs-rotation/{slug}", h.handleDockerLogsApplyRotation)
	rr.role("admin", "POST /api/ssh/nginx-cleanup/{slug}", h.handleNginxCleanup)
	rr.role("admin", "POST /api/ssh/grafana-agent-setup/{slug}", h.handleGrafanaAgentSetup)
	rr.auth("GET /api/ssh/host-config/{slug}", h.handleHostSSHConfig)
	rr.role("editor", "GET /api/ssh/custom-operations", h.handleListCustomOps)
	rr.role("admin", "POST /api/ssh/custom-operations", h.handleCreateCustomOp)
	rr.role("admin", "PUT /api/ssh/custom-operations/{id}", h.handleUpdateCustomOp)
	rr.role("admin", "DELETE /api/ssh/custom-operations/{id}", h.handleDeleteCustomOp)
	rr.role("editor", "POST /api/ssh/custom-operations/{id}/run/{slug}", h.handleRunCustomOp)
	rr.role("admin", "POST /api/ssh/os-updates/runs", h.handleStartOSUpdate)
	rr.role("admin", "GET /api/ssh/os-updates/runs", h.handleListOSUpdates)
	rr.role("admin", "GET /api/ssh/os-updates/runs/{id}", h.handleGetOSUpdate)
	rr.role("admin", "POST /api/ssh/os-updates/runs/{id}/cancel", h.handleCancelOSUpdate)
	rr.role("admin", "GET /api/ssh/os-updates/latest", h.handleLatestOSUpdates)
	rr.role("admin", "GET /api/ssh/os-updates/config", h.handleOSUpdateConfig)
	rr.role("admin", "POST /api/ssh/os-updates/restores", h.handleStartOSRestore)
	rr.role("admin", "GET /api/ssh/os-updates/runs/{id}/hosts/{host_id}/backup", h.handleOSBackupLink)
	rr.role("admin", "DELETE /api/ssh/os-updates/runs/{id}/hosts/{host_id}/backup", h.handleOSBackupDelete)
	rr.role("admin", "GET /api/ssh/os-updates/backups", h.handleListOSBackups)
	rr.role("admin", "GET /api/hosts/{slug}/backup-profile", h.handleGetBackupProfile)
	rr.role("admin", "PUT /api/hosts/{slug}/backup-profile", h.handleUpdateBackupProfile)
	rr.role("admin", "POST /api/hosts/{slug}/ssh-host-key/reset", h.handleResetSSHHostKey)
	rr.role("admin", "GET /api/ssh/host-keys/duplicates", h.handleSharedSSHHostKeys)
}

// hostKeyView is a pinned SSH host key as the UI shows it.
type hostKeyView struct {
	Fingerprint string     `json:"fingerprint"`
	KeyType     string     `json:"key_type"`
	PinnedAt    *time.Time `json:"pinned_at"`
}

// handleResetSSHHostKey drops a host's pinned SSH host key.
//
//	@Summary		Re-trust a host's SSH host key
//	@Description	Admin. Drops the pinned key; the next successful login pins the key the host shows then. Written to the host's operation log.
//	@Tags			ssh
//	@Produce		json
//	@Param			slug	path		string	true	"Host slug"
//	@Success		200		{object}	map[string]string
//	@Failure		401		{object}	httpx.ErrorResponse
//	@Failure		403		{object}	httpx.ErrorResponse
//	@Failure		404		{object}	httpx.ErrorResponse
//	@Failure		500		{object}	httpx.ErrorResponse
//	@Router			/api/hosts/{slug}/ssh-host-key/reset [post]
func (h *sshHandlers) handleResetSSHHostKey(w http.ResponseWriter, r *http.Request) {
	host := h.requireHost(w, r)
	if host == nil {
		return
	}
	repo := store.NewHostRepo(h.db.SQL)
	old, _, err := repo.SSHHostKey(r.Context(), host.ID)
	if err != nil {
		jsonServerError(w, r, "failed to load host key", err)
		return
	}
	if err := repo.ResetSSHHostKey(r.Context(), host.ID); err != nil {
		jsonServerError(w, r, "failed to reset host key", err)
		return
	}
	was := "no pinned key"
	if fp, typ := service.HostKeyFingerprint(old); fp != "" {
		was = "was " + typ + " " + fp
	}
	h.logOperation(r, host.ID, "host-key-reset", nil, "success", was)
	jsonOK(w, map[string]string{"status": "reset"})
}

// sharedHostKey is one SSH host key pinned on several hosts.
type sharedHostKey struct {
	key         string
	Fingerprint string                   `json:"fingerprint"`
	KeyType     string                   `json:"key_type"`
	Hosts       []store.SSHHostKeyHolder `json:"hosts"`
}

// handleSharedSSHHostKeys lists the SSH host keys pinned on more than one
// host: VMs cloned from one template, which can impersonate each other.
//
//	@Summary		SSH host keys shared by several hosts
//	@Description	Admin. One entry per pinned key held by more than one live host, with those hosts.
//	@Tags			ssh
//	@Produce		json
//	@Success		200	{array}		sharedHostKey
//	@Failure		401	{object}	httpx.ErrorResponse
//	@Failure		403	{object}	httpx.ErrorResponse
//	@Failure		500	{object}	httpx.ErrorResponse
//	@Router			/api/ssh/host-keys/duplicates [get]
func (h *sshHandlers) handleSharedSSHHostKeys(w http.ResponseWriter, r *http.Request) {
	holders, err := store.NewHostRepo(h.db.SQL).SharedSSHHostKeys(r.Context())
	if err != nil {
		jsonServerError(w, r, "failed to load host keys", err)
		return
	}
	out := []sharedHostKey{}
	for _, hk := range holders {
		if n := len(out); n == 0 || out[n-1].key != hk.Key {
			fp, typ := service.HostKeyFingerprint(hk.Key)
			out = append(out, sharedHostKey{key: hk.Key, Fingerprint: fp, KeyType: typ})
		}
		out[len(out)-1].Hosts = append(out[len(out)-1].Hosts, hk)
	}
	jsonOK(w, out)
}

// recordScan applies a successful capture to Bridge: the host's specs and
// resource tags, the stored scan, then services, dependencies (OS row
// included), web DNS and git links. Outcomes go into result; none of the
// later steps fails the scan. Shared by the scan and the OS update runs.
func (h *sshHandlers) recordScan(ctx context.Context, host *models.Host, vmInfo *sshtest.VMInfo, result map[string]any) {
	// Secrets on the scanned command lines go to the vault first, written by
	// whoever ran the scan (a job: the system actor). vmInfo keeps only
	// {{secret:<id>}} — the stored scan and the response are both built from
	// it — and a value the vault didn't take is blanked anyway.
	// Whether root needs a password here: what lets later root operations run
	// on a host with no stored password (sudoSecret).
	if err := store.NewHostRepo(h.db.SQL).SetSudoNoPasswd(ctx, host.ID, vmInfo.SudoNoPasswd); err != nil {
		log.Printf("[ssh] scan host=%s: sudo_nopasswd not stored: %v", host.OficialSlug, err)
	} else {
		host.SudoNoPasswd = vmInfo.SudoNoPasswd
	}

	var actor int64
	if u := auth.UserFromContext(ctx); u != nil {
		actor = u.ID
	}
	if n, err := service.RecordScanSecrets(ctx, h.db, host.ID, actor, vmInfo); err != nil {
		result["scan_secrets_error"] = err.Error()
		log.Printf("[ssh] scan secrets host=%s: %d stored, some blanked without being stored", host.OficialSlug, n)
	}
	// The host's CPU / RAM / disk specs follow every scan that measured
	// them: a resized VM, or a disk total that now counts every partition
	// (storage.go), would otherwise keep its first value forever.
	updated := false
	for _, spec := range []struct {
		field   *string
		scanned string
	}{
		{&host.RecursoCPU, vmInfo.CPU},
		{&host.RecursoRAM, vmInfo.RAM},
		{&host.RecursoArmazenamento, vmInfo.Storage},
	} {
		if spec.scanned != "" && spec.scanned != " vCPU" && *spec.field != spec.scanned {
			*spec.field = spec.scanned
			updated = true
		}
	}
	// Check resource usage thresholds
	cpuPct := parsePercent(vmInfo.CPUUsage)
	ramPct := parsePercent(vmInfo.RAMPercent)
	diskPct := parsePercent(vmInfo.DiskPercent)

	if cpuPct > 80 || ramPct > 80 || diskPct > 80 {
		host.PrecisaManutencao = true
		updated = true
		result["resource_alert"] = true
		store.NewTagRepo(h.db.SQL).Add(ctx, "host", host.ID, "alerta-recursos")
		store.NewTagRepo(h.db.SQL).Remove(ctx, "host", host.ID, "sub-utilizado")
	} else if cpuPct > 0 && cpuPct < 5 && ramPct > 0 && ramPct < 5 && diskPct > 0 && diskPct < 5 {
		result["sub_utilized"] = true
		store.NewTagRepo(h.db.SQL).Add(ctx, "host", host.ID, "sub-utilizado")
		store.NewTagRepo(h.db.SQL).Remove(ctx, "host", host.ID, "alerta-recursos")
		if host.PrecisaManutencao {
			host.PrecisaManutencao = false
			updated = true
		}
	} else {
		store.NewTagRepo(h.db.SQL).Remove(ctx, "host", host.ID, "alerta-recursos")
		store.NewTagRepo(h.db.SQL).Remove(ctx, "host", host.ID, "sub-utilizado")
		if host.PrecisaManutencao {
			host.PrecisaManutencao = false
			updated = true
		}
	}

	// A corrupted filesystem tags the host, so the hosts list finds every one
	// in the fleet. A storage probe that didn't answer changes nothing.
	if len(vmInfo.Filesystems) > 0 {
		if len(sshtest.CorruptFilesystems(vmInfo.Filesystems)) > 0 {
			store.NewTagRepo(h.db.SQL).Add(ctx, "host", host.ID, "filesystem-corrompido")
		} else {
			store.NewTagRepo(h.db.SQL).Remove(ctx, "host", host.ID, "filesystem-corrompido")
		}
	}

	if updated {
		store.NewHostRepo(h.db.SQL).Update(ctx, host)
	}
	// Annotate scanned SSH keys with managed status from DB
	if len(vmInfo.SSHKeys) > 0 {
		dbKeys, _ := vault.SharedKeyNames(ctx, h.db.SQL)
		matched := 0
		for i, sk := range vmInfo.SSHKeys {
			if name, ok := dbKeys[sk.Fingerprint]; ok && sk.Fingerprint != "" {
				vmInfo.SSHKeys[i].Managed = true
				vmInfo.SSHKeys[i].ManagedName = name
				matched++
			}
			if !vmInfo.SSHKeys[i].Managed {
				log.Printf("[ssh] scan-annotate host=%s unmatched user=%s source=%s fp=%s (no DB key with this fingerprint)",
					host.OficialSlug, sk.User, sk.Source, sk.Fingerprint)
			}
		}
		log.Printf("[ssh] scan-annotate host=%s scanned=%d matched=%d db_keys=%d",
			host.OficialSlug, len(vmInfo.SSHKeys), matched, len(dbKeys))
	}
	// Store scan snapshot in DB
	if scanJSON, err := json.Marshal(vmInfo); err == nil {
		if dbErr := store.NewHostScanRepo(h.db.SQL).Create(ctx, host.ID, string(scanJSON)); dbErr != nil {
			result["scan_save_error"] = dbErr.Error()
		} else {
			result["scan_saved"] = true
		}
	}

	// Reconcile discovered services — containers plus host-level catalog
	// hits. Runs on every scan, including one that found nothing: that is
	// how a stopped workload gets marked offline. ContainersKnown tells
	// the reconciler whether an empty container list means "none run here"
	// or "docker wouldn't answer".
	inv := store.DiscoveredInventory{
		Containers:      vmInfo.ParsedContainers,
		ContainersKnown: vmInfo.ContainersKnown,
		Services:        vmInfo.ServiceInventory,
	}
	if reconcileErr := store.NewServiceRepo(h.db.SQL).ReconcileDiscovered(ctx, host.ID, inv); reconcileErr != nil {
		result["reconcile_error"] = reconcileErr.Error()
	} else {
		result["services_reconciled"] = true
	}
	// Dependency inventory (versions on the host and in its containers),
	// after reconcile so container rows can point at their service. A
	// failure is reported, never fails the scan.
	if depErr := service.RecordDependencies(ctx, h.db.SQL, host.ID, *vmInfo); depErr != nil {
		result["dependencies_error"] = depErr.Error()
	}
	// Site services (C.3): each host web docroot becomes a "site" service,
	// the natural app parent for captured DB logins / discovered databases.
	// Before RecordWebDNS, which links each one to its DNS record. Never fails
	// the scan.
	if siteSum, siteErr := service.RecordSiteServices(ctx, h.db.SQL, host, *vmInfo); siteErr != nil {
		result["site_services_error"] = siteErr.Error()
	} else {
		result["site_services"] = siteSum
	}
	// Web-server site names → DNS records linked to this host and to the
	// services serving them (created when new and resolvable). After
	// reconcile, so the services exist. Never fails the scan.
	if webDNS, webErr := service.RecordWebDNS(ctx, h.db.SQL, host, *vmInfo, service.LookupHost); webErr != nil {
		result["web_dns_error"] = webErr.Error()
	} else {
		result["web_dns"] = webDNS
	}
	// Other hosts' web routes aimed at this one resolve against this scan, so
	// a backend scanned after its proxy closes the link. Never fails the scan.
	if inbound, inErr := service.LinkInboundRoutes(ctx, h.db.SQL, host, *vmInfo, service.LookupHost); inErr != nil {
		result["web_routes_inbound_error"] = inErr.Error()
	} else {
		result["web_routes_inbound"] = inbound
	}
	// Git remotes on the configured GitLab → this host's scan links
	// (path-keyed, visible to the token or not). Never fails the scan.
	if gls, glErr := gitlabclient.LoadSettings(h.db.SQL, h.db.Encryptor); glErr != nil {
		result["git_links_error"] = glErr.Error()
	} else if gls.Enabled {
		if sum, gitErr := service.RecordGitLinks(ctx, h.db.SQL, host.ID, *vmInfo, gls.BaseURL); gitErr != nil {
			result["git_links_error"] = gitErr.Error()
		} else if sum != nil {
			result["git_links"] = sum
		}
	}
	// Atlas database rows from the A5 DB-metadata probe + Phase 1's
	// credential_sources (RecordScanSecrets filled them above). Only adds a
	// discovered row per new schema. Never fails the scan.
	if dbSum, dbErr := service.RecordScanDatabases(ctx, h.db.SQL, host, *vmInfo); dbErr != nil {
		result["scan_databases_error"] = dbErr.Error()
	} else {
		result["scan_databases"] = dbSum
	}
}
