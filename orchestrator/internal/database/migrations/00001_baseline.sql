-- Every table as it stands when the numbered migrations begin. Databases of earlier
-- releases hold most of them already, so each statement leaves an existing one alone;
-- the next migration adds the columns that theirs may lack.

-- +goose Up
CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    gateway_level INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT,
    timestamp INTEGER NOT NULL,
    event_type TEXT NOT NULL,
    actor TEXT NOT NULL,
    payload TEXT
);

CREATE TABLE IF NOT EXISTS executions (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    proposal_id TEXT,
    command TEXT NOT NULL,
    mode TEXT NOT NULL DEFAULT 'manual_terminal',
    status TEXT NOT NULL,
    output TEXT,
    error TEXT,
    pinned_ips TEXT,
    mcp_tool TEXT,
    mcp_args TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS chat_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id TEXT NOT NULL,
    role TEXT NOT NULL,
    content TEXT NOT NULL,
    payload TEXT,
    created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_session ON audit_log(session_id);
CREATE INDEX IF NOT EXISTS idx_executions_session ON executions(session_id);
CREATE INDEX IF NOT EXISTS idx_chat_messages_session ON chat_messages(session_id, id);

CREATE TABLE IF NOT EXISTS targets (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    value TEXT NOT NULL,
    in_scope INTEGER NOT NULL DEFAULT 1,
    notes TEXT,
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS findings (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    target_id TEXT,
    severity TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT,
    evidence TEXT,
    source TEXT NOT NULL DEFAULT 'manual',
    task_id TEXT,
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS procedural_memory (
    id TEXT PRIMARY KEY,
    tool TEXT NOT NULL,
    command_pattern TEXT NOT NULL,
    outcome TEXT NOT NULL,
    context_tags TEXT,
    note TEXT,
    hit_count INTEGER NOT NULL DEFAULT 1,
    last_used_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS persistent_context (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    origin TEXT NOT NULL DEFAULT 'agent',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_k_targets_session ON targets(session_id);
CREATE INDEX IF NOT EXISTS idx_k_findings_session ON findings(session_id);
CREATE INDEX IF NOT EXISTS idx_k_procedural_tool ON procedural_memory(tool);
CREATE INDEX IF NOT EXISTS idx_k_context_session ON persistent_context(session_id);

CREATE TABLE IF NOT EXISTS embeddings (
    id TEXT PRIMARY KEY,
    source_table TEXT NOT NULL,
    source_id TEXT NOT NULL,
    model TEXT NOT NULL,
    dim INTEGER NOT NULL,
    vector BLOB NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_embeddings_source ON embeddings(source_table, source_id, model);

CREATE TABLE IF NOT EXISTS assets (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    parent_id TEXT,
    type TEXT NOT NULL,
    value TEXT NOT NULL,
    metadata TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_k_assets_session ON assets(session_id);
CREATE INDEX IF NOT EXISTS idx_k_assets_parent ON assets(parent_id);

CREATE TABLE IF NOT EXISTS program_scope_rules (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    pattern TEXT NOT NULL,
    kind TEXT NOT NULL,
    note TEXT,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_k_scope_rules_session ON program_scope_rules(session_id);

CREATE TABLE IF NOT EXISTS agent_tasks (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    goal TEXT NOT NULL,
    status TEXT NOT NULL,
    plan TEXT,
    steps_used INTEGER NOT NULL DEFAULT 0,
    step_budget INTEGER NOT NULL DEFAULT 15,
    summary TEXT,
    findings TEXT,
    question TEXT,
    last_error TEXT,
    checkpoint TEXT,
    tokens_used INTEGER NOT NULL DEFAULT 0,
    parent_task_id TEXT,
    finding_records TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tasks_session ON agent_tasks(session_id);
CREATE TABLE IF NOT EXISTS agent_activity (
    id TEXT PRIMARY KEY, session_id TEXT NOT NULL, task_id TEXT NOT NULL,
    parent_task_id TEXT, kind TEXT NOT NULL, summary TEXT NOT NULL,
    detail TEXT, timestamp INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS idx_activity_session ON agent_activity(session_id);

CREATE TABLE IF NOT EXISTS pending_skills (
    id TEXT PRIMARY KEY,
    status TEXT NOT NULL DEFAULT 'pending',
    origin TEXT NOT NULL DEFAULT 'auto',
    task_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    name TEXT NOT NULL,
    draft_yaml TEXT NOT NULL,
    trajectory TEXT NOT NULL,
    threat_scan_result TEXT,
    reject_reason TEXT,
    created_at INTEGER NOT NULL,
    resolved_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_pending_skills_status ON pending_skills(status);
CREATE INDEX IF NOT EXISTS idx_pending_skills_task ON pending_skills(task_id);
