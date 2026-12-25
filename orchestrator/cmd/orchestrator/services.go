package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"log/slog"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/controlaccess"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/executor"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/retention"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
	"github.com/n0connect/yummi/orchestrator/internal/sandboxmcp"
	"github.com/n0connect/yummi/orchestrator/internal/session"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
	"github.com/n0connect/yummi/orchestrator/internal/tlsutil"
)

const (
	proposalPurgeEvery = 5 * time.Minute
	// A 6h check is plenty of resolution for a retention window in days.
	retentionCheckEvery = 6 * time.Hour
)

// services are the long-lived parts of the program that need no model.
type services struct {
	db         *sql.DB
	sessions   *session.Manager
	knowledge  *knowledge.Store
	tasks      *agent.Store
	curator    *skillcurator.Store // nil = auto-skill-creation is off
	approvals  *conductor.ApprovalStore
	executions *execution.Store
	bridge     *sandbox.Bridge
	gateway    *gateway.Client
	sandboxMCP *sandboxmcp.Client

	// Set by connectModels.
	assistant *conductor.Engine // nil = persona could not be loaded
	ollama    *llm.Client
	embedder  *llm.Client // nil = no semantic retrieval
}

// commandHardCap is how long the agent loop waits for one command or tool call.
func (s *services) commandHardCap() time.Duration { return s.bridge.Timeout() + commandGrace }

// openServices opens the database, the stores and the connections to the
// gateway and the sandbox, and starts their background work.
func openServices(ctx context.Context, cfg *config.Config) (*services, error) {
	if _, err := controlaccess.ParsePeers(cfg.OperatorAllowedPeers); err != nil {
		return nil, err
	}
	db, err := session.OpenDB(cfg.DatabasePath)
	if err != nil {
		return nil, err
	}
	svc := &services{
		db:         db,
		sessions:   session.NewManager(db),
		approvals:  conductor.NewApprovalStore(conductor.DefaultApprovalTTL),
		executions: execution.NewStoreWithDB(db),
		bridge:     sandbox.NewBridge(cfg.SandboxContainer),
		gateway:    newGatewayClient(cfg),
		// One persistent MCP session into the sandbox container, reached like
		// sandbox.Bridge.Exec via docker exec but held open (-i). It feeds the
		// executor's MCP path whichever agent backend is active.
		sandboxMCP: sandboxmcp.NewClient(cfg.SandboxContainer),
	}
	svc.bridge.SetTimeout(cfg.SandboxExecTimeout) // no-op when unset — Bridge keeps its own generous default

	// knowledge owns the world model (targets, findings, procedural memory). It
	// creates and migrates its tables here so every writer shares one store.
	if svc.knowledge, err = knowledge.NewStore(db); err != nil {
		svc.close()
		return nil, err
	}
	// The agent loop's commands run through the execution store, so they get
	// scope checks, sandbox exec, persistence and ws events for free.
	if svc.tasks, err = agent.NewStore(db); err != nil {
		svc.close()
		return nil, err
	}
	// Candidate skills drafted from successful tasks, quarantined until an
	// operator approves them. Optional: without it that feature is off.
	if svc.curator, err = skillcurator.NewStore(db); err != nil {
		logging.Failure("skill curator disabled", err)
		svc.curator = nil
	}

	// Single-command output enters conductor history only through the UI's typed
	// from_feedback turn after execution threat review. Appending raw processor
	// output here would both duplicate feedback and bypass that hold.
	svc.executions.SetProcessor(executor.New(svc.bridge, svc.gateway, svc.knowledge, svc.sandboxMCP).ProcessFunc())

	svc.approvals.StartPurger(ctx, proposalPurgeEvery)
	// Off unless the operator sets YUMMI_DATA_RETENTION_DAYS (see
	// internal/retention's package doc for what is and is never pruned).
	retention.StartPurger(ctx, db, cfg.DataRetentionDays, retentionCheckEvery)
	return svc, nil
}

func (s *services) close() {
	if err := s.sandboxMCP.Close(); err != nil {
		slog.Debug("sandbox tool connection was already gone", "error", err)
	}
	if err := s.db.Close(); err != nil {
		logging.Failure("close database", err)
	}
}

// newGatewayClient connects over the plain Unix socket unless the operator asked
// for mTLS. The certificates are prepared either way, so switching it on later
// needs no extra step.
func newGatewayClient(cfg *config.Config) *gateway.Client {
	client := gateway.NewClient(cfg.GatewaySocket)
	bundle, err := tlsutil.LoadOrGenerate(cfg.TLSDir)
	if err != nil {
		logging.Failure("mTLS bundle unavailable; gateway channel stays plain", err, "tls_dir", cfg.TLSDir)
		return client
	}
	slog.Info("mTLS bundle loaded",
		"tls_dir", cfg.TLSDir,
		"ca_subject", bundle.CACert.Subject.CommonName,
		"leaf_subject", bundle.LeafCert.Subject.CommonName,
		"leaf_expires", bundle.LeafCert.NotAfter)
	if !cfg.GatewayTLS {
		return client
	}
	pool := x509.NewCertPool()
	pool.AddCert(bundle.CACert)
	return client.WithTLS(&tls.Config{
		Certificates: []tls.Certificate{bundle.LeafPair},
		RootCAs:      pool,
		ServerName:   "orchestrator.yummi.local",
		MinVersion:   tls.VersionTLS13,
	})
}
