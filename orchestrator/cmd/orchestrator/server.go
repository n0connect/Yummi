package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/api"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/health"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

const shutdownTimeout = 5 * time.Second

// serve runs the listeners until ctx ends or one of them fails, then stops
// everything within shutdownTimeout.
func serve(ctx context.Context, cfg *config.Config, svc *services, loop agentLoop, logs *logging.Buffer) error {
	// Collects metrics into a ring buffer; pings with tight timeouts.
	metrics := health.New(cfg.OllamaURL, func(c context.Context) bool { return svc.bridge.Ping(c) == nil }, svc.gateway)
	go metrics.Start(ctx)

	failed := make(chan error, 2) // one slot per listener, so that none blocks
	var servers []*http.Server
	start := func(srv *http.Server, addr string, code *apperr.Code) error {
		listener, err := net.Listen("tcp", addr)
		if err != nil {
			return apperr.Wrap(code, err, "listen on %s", addr)
		}
		servers = append(servers, srv)
		go func() {
			if err := srv.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
				failed <- apperr.Wrap(code, err, "serve on %s", addr)
			}
		}()
		return nil
	}

	var err error
	if cfg.SandboxPolicyAddr != "" {
		err = start(policyServer(svc), cfg.SandboxPolicyAddr, apperr.PolicyListenerFailed)
	}
	if err == nil {
		addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
		if err = start(apiServer(cfg, svc, loop, metrics, logs), addr, apperr.ServerFailed); err == nil {
			slog.Info("orchestrator started", "addr", addr, "version", version)
			select {
			case <-ctx.Done():
				slog.Info("shutting down")
			case err = <-failed:
			}
		}
	}
	shutdown(servers, loop)
	return err
}

func shutdown(servers []*http.Server, loop agentLoop) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil {
			logging.Failure("stop listener", apperr.Wrap(apperr.ShutdownIncomplete, err, "shutdown"))
		}
	}
	if loop.curator != nil {
		if err := loop.curator.Wait(ctx); err != nil {
			logging.Failure("stop skill curator", apperr.Wrap(apperr.ShutdownIncomplete, err, "wait for drafts"))
		}
	}
}

// policyServer answers the sandbox's read-only policy questions. It has no
// operator routes.
func policyServer(svc *services) *http.Server {
	return &http.Server{
		Handler:           api.NewSandboxPolicyRouter(svc.gateway),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
}

func apiServer(cfg *config.Config, svc *services, loop agentLoop, metrics *health.Aggregator, logs *logging.Buffer) *http.Server {
	return &http.Server{
		Handler: api.NewRouter(api.Deps{
			Config: cfg, Logs: logs, Metrics: metrics, Version: version,
			Sessions: svc.sessions, Knowledge: svc.knowledge, Executions: svc.executions,
			Assistant: svc.assistant, Approvals: svc.approvals, Ollama: svc.ollama,
			Bridge: svc.bridge, Gateway: svc.gateway, Terminals: svc.sandboxMCP,
			Tasks: svc.tasks, Runner: loop.runner, AgentLLM: loop.llm, SchemaHints: loop.schemaHints,
			Skills: loop.skills, PendingSkills: svc.curator, SkillWorker: loop.curator,
		}),
		// Covers header and body; generous for any request.
		ReadTimeout: 30 * time.Second,
		// Has to exceed the router's own RequestTimeout middleware, or the server
		// would cut the connection before that middleware can answer.
		WriteTimeout: cfg.RequestTimeout() + 30*time.Second,
		IdleTimeout:  90 * time.Second,
	}
}
