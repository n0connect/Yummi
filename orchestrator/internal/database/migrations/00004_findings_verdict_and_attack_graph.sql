-- +goose Up
-- 1. Persist server-judged evidence verdict and oracle classification on findings
--    so reports, memory, and UI clearly separate verified discoveries from
--    unverified candidate claims.
ALTER TABLE findings ADD COLUMN verdict TEXT NOT NULL DEFAULT 'candidate';
ALTER TABLE findings ADD COLUMN oracle_kind TEXT NOT NULL DEFAULT '';

-- 2. Live Attack Graph (world model) tables: typed nodes with canonical-key
--    deduplication and directed edges linking hosts, ports, services, endpoints,
--    credentials, vulnerabilities, and pivot paths.
CREATE TABLE IF NOT EXISTS graph_nodes (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL,
    canonical_key TEXT NOT NULL,
    kind          TEXT NOT NULL,
    label         TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'discovered',
    scope_status  TEXT NOT NULL DEFAULT 'unknown',
    metadata_json TEXT NOT NULL DEFAULT '{}',
    source        TEXT NOT NULL DEFAULT 'agent',
    updated_at    INTEGER NOT NULL,
    UNIQUE(session_id, canonical_key)
);
CREATE INDEX IF NOT EXISTS idx_graph_nodes_session ON graph_nodes(session_id, kind, status);

CREATE TABLE IF NOT EXISTS graph_edges (
    id               TEXT PRIMARY KEY,
    session_id       TEXT NOT NULL,
    src_key          TEXT NOT NULL,
    relation         TEXT NOT NULL,
    dst_key          TEXT NOT NULL,
    evidence_exec_id TEXT NOT NULL DEFAULT '',
    source           TEXT NOT NULL DEFAULT 'agent',
    created_at       INTEGER NOT NULL,
    UNIQUE(session_id, src_key, relation, dst_key)
);
CREATE INDEX IF NOT EXISTS idx_graph_edges_session ON graph_edges(session_id, src_key);
