// Package main is the entry point for the orchestrator. It only wires packages
// together, in this order: storage and connections (services.go), the models
// (models.go), the agent backend (agent.go) and the listeners (server.go).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

const version = "v1.1.1b"

func main() {
	logs := logging.Setup(os.Stdout, slog.LevelInfo)
	if err := run(logs); err != nil {
		logging.Failure("orchestrator stopped with an error", err)
		os.Exit(1)
	}
	slog.Info("orchestrator stopped")
}

func run(logs *logging.Buffer) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()
	svc, err := openServices(ctx, cfg)
	if err != nil {
		return err
	}
	defer svc.close()

	models := resolveModels(ctx, cfg)
	connectModels(cfg, models, svc)

	loop := buildAgent(ctx, cfg, models, svc)
	return serve(ctx, cfg, svc, loop, logs)
}
