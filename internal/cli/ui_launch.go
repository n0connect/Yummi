package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/n0connect/yummi/internal/config"
	"github.com/n0connect/yummi/internal/console"

	"github.com/n0connect/yummi/internal/apperr"
)

const (
	// defaultUIURL must match the orchestrator's default bind address/port
	// (YUMMI_ORCHESTRATOR_HOST/PORT, see orchestrator/internal/config/config.go) —
	// the orchestrator binary serves both the API and the embedded UI assets.
	defaultUIURL          = "http://127.0.0.1:9080"
	readinessTimeout      = 20 * time.Second
	readinessPollInterval = 500 * time.Millisecond
)

type launchContext struct {
	UIURL               string
	SandboxStatus       string
	GatewayStatus       string
	OrchestratorStarted bool
	LogPath             string
}

func runUI(stdout, stderr io.Writer) int {
	ctx := &launchContext{UIURL: uiURL()}

	// ── Pre-flight checks ──────────────────────────────────────────────────
	console.Section(stdout, "Yummi Pre-flight")
	if !runPreflightChecks(stdout) {
		console.Fail(stderr, "pre-flight", "run 'yummi --doctor' for details")
		return 1
	}

	// ── Start orchestrator if not already running ───────────────────────────────────
	console.Section(stdout, "Starting Services")
	console.Info(stdout, "orchestrator", "checking…")
	startedCmd, startedLogPath, err := ensureOrchestratorRunning(ctx.UIURL)
	if err != nil {
		console.Error(stderr, "start orchestrator", err)
		printStartupHints(stderr)
		return 1
	}
	if startedCmd != nil {
		ctx.OrchestratorStarted = true
		ctx.LogPath = startedLogPath
		console.Success(stdout, "orchestrator", "spawned → "+startedLogPath)
	} else {
		console.Success(stdout, "orchestrator", "already running")
	}

	// ── Wait for readiness ─────────────────────────────────────────────────
	console.Section(stdout, "Waiting for Readiness")
	console.Info(stdout, "health probes", "sandbox + gateway (timeout 20s)…")
	readyErr := waitUntilReady(ctx.UIURL, readinessTimeout, func(sandbox, gateway string) {
		ctx.SandboxStatus = sandbox
		ctx.GatewayStatus = gateway
	})
	if readyErr != nil {
		if startedCmd != nil {
			stopSpawnedProcess(stderr, startedCmd)
		}
		console.Error(stderr, "wait for services", readyErr)
		printReadinessDetails(stderr, ctx)
		printStartupHints(stderr)
		return 1
	}
	console.Success(stdout, "sandbox container", ctx.SandboxStatus)
	console.Success(stdout, "gateway trust boundary", ctx.GatewayStatus)

	// ── Open browser ───────────────────────────────────────────────────────
	console.Section(stdout, "Launching UI")
	console.Info(stdout, "browser", ctx.UIURL)
	if err := openAppWindow(ctx.UIURL); err != nil {
		console.Error(stderr, "open UI", err)
		return 1
	}

	console.Success(stdout, "YUMMI", ctx.UIURL)
	if ctx.LogPath != "" {
		console.Info(stdout, "orchestrator log", ctx.LogPath)
	}
	return 0
}

// runPreflightChecks runs startup validations and prints colored step output.
// Returns true if all required checks pass.
func runPreflightChecks(stdout io.Writer) bool {
	pass := true

	// Docker daemon
	if err := checkDockerDaemonErr(); err != nil {
		console.Fail(stdout, "Docker daemon", "not reachable – start Docker Desktop")
		pass = false
	} else {
		console.Success(stdout, "Docker daemon", "running")
	}

	// docker compose plugin
	if err := checkDockerComposeErr(); err != nil {
		console.Fail(stdout, "docker compose", "plugin not found")
		pass = false
	} else {
		console.Success(stdout, "docker compose", "available")
	}

	// orchestrator binary (warn, not fatal — we can still try if already running)
	if _, err := findOrchestratorBinary(); err != nil {
		console.Warn(stdout, "yummi-orchestrator binary", "not found in PATH or next to binary")
	} else {
		console.Success(stdout, "yummi-orchestrator binary", "found")
	}

	// sandbox container state
	state := detectContainerState()
	switch state {
	case "running":
		console.Success(stdout, "sandbox container", "running")
	case "not_found":
		console.Warn(stdout, "sandbox container", "not found – run 'yummi --start'")
	default:
		console.Warn(stdout, "sandbox container", state)
	}

	return pass
}

func uiURL() string {
	if v := os.Getenv("YUMMI_UI_URL"); v != "" {
		return v
	}
	return defaultUIURL
}

func ensureOrchestratorRunning(baseURL string) (*exec.Cmd, string, error) {
	if _, _, err := probeInfra(baseURL); err == nil {
		return nil, "", nil
	}

	home := config.HomeDir()
	logDir := filepath.Join(home, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, "", apperr.Wrap(apperr.OrchestratorStart, err, "create log dir")
	}
	logPath := filepath.Join(logDir, "orchestrator.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, "", apperr.Wrap(apperr.OrchestratorStart, err, "open orchestrator log file")
	}

	orchestratorBin, err := findOrchestratorBinary()
	if err != nil {
		_ = logFile.Close()
		return nil, "", err
	}

	cmd := exec.Command(orchestratorBin)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = os.Environ()

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, "", apperr.Wrap(apperr.OrchestratorStart, err, "start orchestrator (%s)", orchestratorBin)
	}
	_ = logFile.Close()

	return cmd, logPath, nil
}

func stopSpawnedProcess(stderr io.Writer, cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := cmd.Process.Kill(); err != nil {
		console.Warn(stderr, "orchestrator", fmt.Sprintf("process %d could not be stopped: %v", cmd.Process.Pid, err))
		return
	}
	_ = cmd.Wait() // "signal: killed" is what was asked for
	console.Info(stderr, "orchestrator", "stopped again, because the services did not get ready")
}

func findOrchestratorBinary() (string, error) {
	if p := os.Getenv("YUMMI_ORCHESTRATOR_BINARY"); p != "" {
		if existsExecutable(p) {
			return p, nil
		}
		return "", apperr.New(apperr.OrchestratorMissing, "YUMMI_ORCHESTRATOR_BINARY does not exist or is not executable: %s", p)
	}

	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "yummi-orchestrator")
		if runtime.GOOS == "windows" {
			candidate += ".exe"
		}
		if existsExecutable(candidate) {
			return candidate, nil
		}
	}

	name := "yummi-orchestrator"
	if runtime.GOOS == "windows" {
		name = "yummi-orchestrator.exe"
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}

	return "", apperr.New(apperr.OrchestratorMissing, "yummi-orchestrator binary not found (expected next to yummi binary or in PATH)")
}

func existsExecutable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func waitUntilReady(baseURL string, timeout time.Duration, sink func(sandbox, gateway string)) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		sandbox, gateway, err := probeInfra(baseURL)
		if sink != nil {
			sink(sandbox, gateway)
		}
		if err == nil {
			if sandbox == "healthy" && gateway == "connected" {
				return nil
			}
			lastErr = apperr.New(apperr.NotReady, "sandbox=%s gateway=%s", sandbox, gateway)
		} else {
			lastErr = err
		}

		if time.Now().After(deadline) {
			if lastErr == nil {
				lastErr = apperr.New(apperr.NotReady, "unknown readiness failure")
			}
			return lastErr
		}
		time.Sleep(readinessPollInterval)
	}
}

func probeInfra(baseURL string) (string, string, error) {
	sandboxURL, err := joinURL(baseURL, "/api/v1/sandbox/status")
	if err != nil {
		return "unknown", "unknown", err
	}
	gatewayURL, err := joinURL(baseURL, "/api/v1/gateway/status")
	if err != nil {
		return "unknown", "unknown", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	sandbox, err := getStatusField(ctx, sandboxURL)
	if err != nil {
		return "unknown", "unknown", err
	}
	gateway, err := getStatusField(ctx, gatewayURL)
	if err != nil {
		return sandbox, "unknown", err
	}
	return sandbox, gateway, nil
}

func getStatusField(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "unknown", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "unknown", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "unknown", apperr.New(apperr.NotReady, "%s returned status %d", targetURL, resp.StatusCode)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "unknown", err
	}
	status, _ := payload["status"].(string)
	if status == "" {
		return "unknown", apperr.New(apperr.NotReady, "status field missing in readiness payload")
	}
	return status, nil
}

func joinURL(base, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", apperr.Wrap(apperr.URLInvalid, err, "parse YUMMI_UI_URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func openAppWindow(targetURL string) error {
	browsers := browserCandidates()
	var errs []string
	for _, candidate := range browsers {
		execPath, err := resolveBrowserBinary(candidate)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", candidate, err))
			continue
		}

		cmd := exec.Command(execPath, "--app="+targetURL, "--new-window")
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", execPath, err))
			continue
		}
		return nil
	}
	return apperr.New(apperr.BrowserMissing, "no app-window capable browser found (%s)", strings.Join(errs, "; "))
}

func browserCandidates() []string {
	var out []string
	if explicit := strings.TrimSpace(os.Getenv("YUMMI_UI_BROWSER")); explicit != "" {
		out = append(out, explicit)
	}

	switch runtime.GOOS {
	case "darwin":
		out = append(out,
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"google-chrome",
			"chromium",
			"microsoft-edge",
		)
	case "windows":
		out = append(out,
			"chrome.exe",
			"msedge.exe",
			"chromium.exe",
		)
	default:
		out = append(out,
			"google-chrome",
			"google-chrome-stable",
			"chromium",
			"chromium-browser",
			"microsoft-edge",
		)
	}

	return uniqStrings(out)
}

func resolveBrowserBinary(candidate string) (string, error) {
	if candidate == "" {
		return "", apperr.New(apperr.BrowserMissing, "empty candidate")
	}
	if filepath.IsAbs(candidate) {
		if existsExecutable(candidate) {
			return candidate, nil
		}
		return "", apperr.New(apperr.BrowserMissing, "not executable")
	}
	p, err := exec.LookPath(candidate)
	if err != nil {
		return "", err
	}
	return p, nil
}

func uniqStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func printStartupHints(w io.Writer) {
	console.Line(w, "hints:")
	console.Line(w, "  - run: yummi --doctor")
	console.Line(w, "  - start services: yummi --start")
	console.Line(w, "  - verify status: yummi --status")
}

func printReadinessDetails(w io.Writer, lc *launchContext) {
	console.Line(w, "readiness diagnostics:")
	console.Line(w, "  ui_url: %s", lc.UIURL)
	console.Line(w, "  sandbox_status: %s", fallbackStatus(lc.SandboxStatus))
	console.Line(w, "  gateway_status: %s", fallbackStatus(lc.GatewayStatus))
	if lc.OrchestratorStarted {
		console.Line(w, "  orchestrator_started_by_cli: true")
	}
	if lc.LogPath != "" {
		console.Line(w, "  orchestrator_log: %s", lc.LogPath)
	}
}

func fallbackStatus(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}
