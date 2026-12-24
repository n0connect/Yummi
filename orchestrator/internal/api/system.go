package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
)

// ─── System Status ─────────────────────────────────────────────────────────────

// ModuleStatus represents the health of a single system module.
type ModuleStatus struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"` // healthy | degraded | down | unknown
	Details    string         `json:"details,omitempty"`
	UptimeSecs *int64         `json:"uptime_secs,omitempty"`
	Meta       map[string]any `json:"meta,omitempty"`
}

// SystemStatusResponse is the response for GET /api/v1/system/status.
type SystemStatusResponse struct {
	Overall   string         `json:"overall"` // healthy | degraded | down
	Modules   []ModuleStatus `json:"modules"`
	CheckedAt string         `json:"checked_at"`
}

var orchestratorStartTime = time.Now()

// HandleSystemStatus aggregates health from all system modules.
func HandleSystemStatus(bridge *sandbox.Bridge, pc *gateway.Client, dockerSocket string, engine *conductor.Engine, version string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()

		modules := make([]ModuleStatus, 0, 4)

		// ── sandbox ─────────────────────────────────────────────────────────
		sandboxMod := ModuleStatus{Name: "sandbox"}
		if bridge == nil {
			sandboxMod.Status = "not_configured"
			sandboxMod.Details = "bridge not initialized"
		} else {
			sandboxMod.Meta = map[string]any{"container": bridge.ContainerName()}
			if err := bridge.Ping(ctx); err != nil {
				sandboxMod.Status = "down"
				sandboxMod.Details = "container unreachable"
			} else {
				sandboxMod.Status = "healthy"
				sandboxMod.Details = "kali container responding"
			}
		}
		modules = append(modules, sandboxMod)

		// ── gateway ─────────────────────────────────────────────────────────
		gatewayMod := ModuleStatus{Name: "gateway"}
		if pc == nil {
			gatewayMod.Status = "not_configured"
			gatewayMod.Details = "trust boundary not initialized"
		} else if gst, err := pc.GetStatus(); err != nil {
			gatewayMod.Status = "down"
			gatewayMod.Details = "IPC unreachable"
		} else {
			gatewayMod.Status = "healthy"
			gatewayMod.Details = "trust boundary active"
			up := int64(gst.UptimeSecs)
			gatewayMod.UptimeSecs = &up
			gatewayMod.Meta = map[string]any{
				"level":        gst.Level,
				"rules_active": gst.RulesActive,
			}
		}
		modules = append(modules, gatewayMod)

		// ── orchestrator self ────────────────────────────────────────────────
		orchestratorUptime := int64(time.Since(orchestratorStartTime).Seconds())
		hostname, _ := os.Hostname()
		orchestratorMod := ModuleStatus{
			Name:       "orchestrator",
			Status:     "healthy",
			Details:    "orchestrator running",
			UptimeSecs: &orchestratorUptime,
			Meta:       map[string]any{"host": hostname, "version": version},
		}
		modules = append(modules, orchestratorMod)

		// ── conductor ───────────────────────────────────────────────────────
		conductorMod := ModuleStatus{Name: "conductor"}
		if engine == nil {
			conductorMod.Status = "not_configured"
			conductorMod.Details = "conductor engine not loaded"
			conductorMod.Meta = map[string]any{"backend": "none"}
		} else if model := engine.OllamaModel(); model != "" {
			conductorMod.Status = "healthy"
			conductorMod.Details = "LLM backend connected"
			conductorMod.Meta = map[string]any{"backend": engine.Backend(), "model": model}
		} else {
			// No rule-based fallback exists (see conductor.Engine's doc comment):
			// without Ollama configured, Chat/ChatWithHistory decline every
			// request rather than degrading to a simpler engine.
			conductorMod.Status = "degraded"
			conductorMod.Details = "declining all requests (Ollama not configured)"
			conductorMod.Meta = map[string]any{"backend": "none", "persona": engine.PersonaVersion()}
		}
		modules = append(modules, conductorMod)

		// ── docker daemon ────────────────────────────────────────────────────
		dockerMod := checkDockerDaemon(dockerSocket)
		modules = append(modules, dockerMod)

		// ── overall ─────────────────────────────────────────────────────────
		overall := overallStatus(modules)

		writeJSON(w, http.StatusOK, SystemStatusResponse{
			Overall:   overall,
			Modules:   modules,
			CheckedAt: time.Now().UTC().Format(time.RFC3339),
		})
	}
}

// checkDockerDaemon probes Docker availability. When DOCKER_HOST is set to a
// tcp:// address — the hardened deployment's docker-compose.yml points the
// orchestrator at docker-proxy:2375 rather than mounting /var/run/docker.sock
// directly (see the docker-proxy service's CONTAINERS/EXEC/POST allowlist) —
// it dials that instead: the orchestrator container has no socket file to
// stat in that setup, so falling through to the socketPath check would always
// misreport "down" even though `docker` CLI calls (sandbox.Bridge.Exec) work
// fine through the proxy. socketPath remains the fallback for the
// no-DOCKER_HOST, direct-socket-mount case.
func checkDockerDaemon(socketPath string) ModuleStatus {
	if host := os.Getenv("DOCKER_HOST"); strings.HasPrefix(host, "tcp://") {
		return checkDockerTCPHost(strings.TrimPrefix(host, "tcp://"))
	}
	mod := ModuleStatus{Name: "docker"}
	if socketPath == "" {
		mod.Status = "not_configured"
		mod.Details = "docker socket path not set"
		return mod
	}
	if _, err := os.Stat(socketPath); err != nil {
		mod.Status = "down"
		mod.Details = "socket not found: " + socketPath
		return mod
	}
	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		mod.Status = "down"
		mod.Details = "socket unreachable"
		slog.Warn("docker socket unreachable", "error", err, "socket", socketPath)
		return mod
	}
	_ = conn.Close()
	mod.Status = "healthy"
	mod.Details = "daemon responding"
	mod.Meta = map[string]any{"socket": socketPath}
	return mod
}

func checkDockerTCPHost(hostPort string) ModuleStatus {
	mod := ModuleStatus{Name: "docker"}
	conn, err := net.DialTimeout("tcp", hostPort, 2*time.Second)
	if err != nil {
		mod.Status = "down"
		mod.Details = "docker proxy unreachable"
		slog.Warn("docker proxy unreachable", "error", err, "docker_host", hostPort)
		return mod
	}
	_ = conn.Close()
	mod.Status = "healthy"
	mod.Details = "daemon responding (via docker-proxy)"
	mod.Meta = map[string]any{"docker_host": hostPort}
	return mod
}

func overallStatus(modules []ModuleStatus) string {
	hasDown := false
	hasDegraded := false
	for _, m := range modules {
		switch m.Status {
		case "down":
			hasDown = true
		case "degraded":
			hasDegraded = true
		}
	}
	if hasDown {
		return "degraded"
	}
	if hasDegraded {
		return "degraded"
	}
	return "healthy"
}

// ─── System Logs SSE ───────────────────────────────────────────────────────────

// HandleSystemLogs streams log entries to the client via Server-Sent Events.
// On connection it replays the ring buffer snapshot, then streams live entries.
func HandleSystemLogs(lb *logging.Buffer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeError(w, apperr.Unclassified, nil)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Connection", "keep-alive")

		sendEntry := func(e logging.Entry) bool {
			data, err := json.Marshal(e)
			if err != nil {
				return false
			}
			_, writeErr := fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
			return writeErr == nil
		}

		// Replay snapshot
		for _, e := range lb.Snapshot() {
			if !sendEntry(e) {
				return
			}
		}

		// Live stream
		subID, ch := lb.Subscribe()
		defer lb.Unsubscribe(subID)

		for {
			select {
			case <-r.Context().Done():
				return
			case e, ok := <-ch:
				if !ok {
					return
				}
				if !sendEntry(e) {
					return
				}
			}
		}
	}
}
