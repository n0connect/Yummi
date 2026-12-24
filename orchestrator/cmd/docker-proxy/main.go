// docker-proxy is the fixed-container, non-root Docker execution broker.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/dockerproxy"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

func main() {
	logging.Setup(os.Stdout, slog.LevelInfo)
	if err := run(); err != nil {
		logging.Failure("docker broker stopped", err)
		os.Exit(1)
	}
}

// setting keeps an empty value: an operator who cleared a variable gets an error
// about it, not a default.
func setting(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return fallback
}

func run() error {
	socket := setting("YUMMI_DOCKER_SOCKET", "/var/run/docker.sock")
	broker, err := dockerproxy.New(dockerproxy.Config{
		Socket:    socket,
		Container: setting("YUMMI_SANDBOX_CONTAINER", "yummi-sandbox"),
		Peers:     strings.Split(setting("YUMMI_DOCKER_PROXY_PEERS", "172.21.0.3/32,127.0.0.1/32,::1/128"), ","),
	})
	if err != nil {
		return err
	}
	info, err := os.Stat(socket)
	if err != nil {
		return apperr.Wrap(apperr.BrokerConfigInvalid, err, "YUMMI_DOCKER_SOCKET")
	}
	if info.Mode()&os.ModeSocket == 0 {
		return apperr.New(apperr.BrokerConfigInvalid, "YUMMI_DOCKER_SOCKET must identify an existing Unix socket")
	}
	addr := setting("YUMMI_DOCKER_PROXY_ADDR", ":2375")
	if addr == "" {
		return apperr.New(apperr.BrokerConfigInvalid, "YUMMI_DOCKER_PROXY_ADDR must not be empty")
	}
	server := &http.Server{
		Addr: addr, Handler: broker,
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	slog.Info("docker broker started", "addr", addr)
	return apperr.Wrap(apperr.BrokerUpstream, server.ListenAndServe(), "serve on %s", addr)
}
