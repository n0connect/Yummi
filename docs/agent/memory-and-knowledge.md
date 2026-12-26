[Back to Project README](../../README.md) · [Docs index](../README.md) · [Agent overview](overview.md)

# Memory & The Knowledge Store

`orchestrator/internal/knowledge` owns the agent's world model: targets, security findings, procedural tactics, persistent context, and the Attack Surface Management (ASM) asset matrix.

---

## Table of Contents

- [The Six Kinds of Structured Knowledge](#six-kinds)
- [Attack Surface Management (ASM) & Asset Hierarchy](#asm-matrix)
- [Program Scope Rules & Bug Bounty Bookkeeping](#program-scope)
- [Target-Scrubbing & Procedural Memory](#target-scrubbing)
- [Retrieval Architecture: Structured vs Semantic](#retrieval)
- [SQLite Vector Embeddings & Cosine Ranking](#embeddings)
- [Persistent Context: The Never-Forget Layer](#persistent-context)

---

## The Six Kinds of Structured Knowledge <a id="six-kinds"></a>

```text
+-----------------------------------------------------------------------------------+
|                              KNOWLEDGE STORE MEMORY LAYERS                        |
|                                                                                   |
|   +--------------------------+  +--------------------------+  +-----------------+ |
|   |         Target           |  |         Finding          |  |    AssetNode    | |
|   | (Declared / In-Scope IP) |  | (Structured Vulnerability|  | (Hierarchical   | |
|   | Scope: Session           |  |  with Evidence PoC)      |  |  Attack Surface)| |
|   +--------------------------+  +--------------------------+  +-----------------+ |
|                                                                                   |
|   +--------------------------+  +--------------------------+  +-----------------+ |
|   |        ScopeRule         |  |    PersistentContext     |  |     Tactic      | |
|   | (Bug-Bounty Include /    |  | (Session factual memory, |  | (Cross-session  | |
|   |  Exclude direct policy)  |  |  compact-resilient)      |  |  target-scrub)  | |
|   +--------------------------+  +--------------------------+  +-----------------+ |
+-----------------------------------------------------------------------------------+
```

| Type | Go Struct | Target / Scope Value | Lifetime | Description |
|---|---|---|---|---|
| **Target** | `Target` | Explicit IP / Hostname | Session-scoped | Declared/discovered target record; not a gateway allow rule. |
| **Finding** | `Finding` | Linked via `TargetID` | Session-scoped | Recorded security claim, severity, evidence and optional PoC; storage alone does not verify exploitation. |
| **AssetNode** | `AssetNode` | Domain / Endpoint / IP | Session-scoped | Node in hierarchical attack surface tree. |
| **ScopeRule** | `ScopeRule` | Hostname glob pattern | Session-scoped | Bug bounty include/exclude directives for report gating. |
| **PersistentContext** | `PersistentContext` | Session-specific | Session-scoped | Contextual facts persisted across prompt compaction. |
| **Tactic** | `Tactic` | **No** (Strictly scrubbed) | Cross-session | Command patterns and tool behaviors that succeeded across tasks. |

---

## Attack Surface Management (ASM) & Asset Hierarchy <a id="asm-matrix"></a>

The Knowledge Store organizes discovered assets into a structured hierarchical tree:

```text
AssetDomain (example.com)
  |
  |-- AssetSubdomain (api.example.com)
  |     |
  |     |-- AssetIP (10.0.0.5)
  |     |     |
  |     |     \-- AssetPort (443/TCP - HTTPS)
  |     |
  |     \-- AssetEndpoint (GET /v1/users)
  |           |
  |           |-- AssetParameter (id)
  |           \-- AssetParameter (filter)
  |
  \-- AssetSubdomain (vault.example.com)
        |
        \-- AssetCloudBucket (s3://vault-backups-example)
```

### Supported Asset Types (`AssetType`):
- `domain`, `subdomain`, `ip`, `port`, `endpoint`, `parameter`, `technology`, `cloud_bucket`, `secret`.

### API Retrieval:
- `GET /api/v1/sessions/{sessionID}/assets?format=tree` -> Returns nested JSON hierarchy.
- `GET /api/v1/sessions/{sessionID}/assets?format=flat` -> Returns flat asset list with parent pointers.

---

## Program Scope Rules & Bug Bounty Bookkeeping <a id="program-scope"></a>

A bug bounty engagement's published rules of engagement define which domains are in-scope and which are out-of-scope. Submitting findings on out-of-scope assets is a serious violation. `orchestrator/internal/knowledge/program_scope.go` provides dedicated bookkeeping for this policy:

```go
type ScopeRule struct {
    ID        string        `json:"id"`
    SessionID string        `json:"session_id"`
    Pattern   string        `json:"pattern"` // e.g. "example.com" or "*.example.com"
    Kind      ScopeRuleKind `json:"kind"`    // "include" or "exclude"
    Note      string        `json:"note,omitempty"`
    CreatedAt int64         `json:"created_at"`
}
```

### Key Properties & Invariants:
1. **Knowledge-Layer Only**: Program Scope Rules do not modify `nftables` or network packets (that remains the sole purview of the Rust gateway daemon). Instead, they classify assets and safeguard reporting.
2. **Wildcard & Subdomain Matching**: `*.example.com` matches the apex domain (`example.com`) as well as any subdomain at any depth (`api.example.com`, `v1.dev.example.com`).
3. **Precedence**: `exclude` rules take strict precedence over `include` rules.
4. **Report Scope Classification & Warnings**: The report engine (`internal/report`) queries `ClassifyScope` for discovered host assets and renders in-scope/out-of-scope status in the report table, printing a prominent warning if out-of-scope hosts are detected. It does not automatically filter them out or modify network permissions.
5. **Live Classifier API**: Operators and UI panels can evaluate any hostname or URL against active rules via `POST /api/v1/sessions/{sessionID}/scope-rules/classify`.

---

## Target-Scrubbing & Procedural Memory <a id="target-scrubbing"></a>

Procedural tactics record what tool invocations succeed or fail. To prevent cross-client data leakage:

```text
Raw Command:          nmap -sV -p 443 192.168.1.50
Target Scrubbing:     nmap -sV -p 443 <TARGET>
Storage on Disk:      Tactic{CommandPattern: "nmap -sV -p 443 <TARGET>", Outcome: "worked"}
```

Before saving procedural memory, `scrubTarget()` replaces every target with `<TARGET>`: all arguments that `scope.ExtractTargets` recognizes, hosts after `@` or `//` (`root@host`, `//host/share`) and every IPv4 address in the text. A command is skipped if an extracted target cannot be removed. In doubt it removes too much: a bare file name such as `words.txt` has the shape of a host name. Stored patterns are scrubbed again when they are read, because older versions removed only the first target; the rows on disk stay as they were written. Credentials become `<SECRET>` with the option or key kept (`knowledge/secrets.go`): values of password, user, hash, token and key options, URL and `user:pass@host` logins, secret headers and assignments, JSON keys named like them, known token shapes (including JWTs and crypt and Kerberos hashes) and hex strings of 32 characters or more. `-p` stays for port tools such as nmap and ssh. A few positional forms are covered (`knowledge/secretargs.go`): `echo`/`printf` piped into `sudo -S`, `su`, `passwd` or `chpasswd`, here-strings, `net user NAME PASSWORD` and the `onesixtyone` community. A command is not stored when such a form cannot be followed: a password prompt fed by a here-document or by a pipe with any stage but a direct `echo` or `printf`, a credential JSON key holding an object or a list, or a nested command with an open quote in which a credential shows once its quotes are read as spaces. Other plain arguments (`smbclient //host/share pass`), secrets inside a file and shapes not listed are not recognized. Opening the store rewrites rows of earlier releases, merges those that become equal and drops their vectors. File paths, single-label host names and IPv6 addresses inside a longer word are not recognized. Foreign template placeholders and threat patterns are rejected. Reuse across sessions must not be described as a blanket guarantee against engagement-data leakage. See `knowledge/procedural.go`.

---

## Retrieval Architecture: Structured vs Semantic <a id="retrieval"></a>

```text
                               Agent Task Goal + Tools
                                          |
                                          v
                         +--------------------------------+
                         |      RetrievalStrategy         |
                         +----------------+---------------+
                                          |
                   +----------------------+----------------------+
                   |                                             |
        [StructuredRetrieval]                         [SemanticRetrieval]
                   |                                             |
   - Keyword overlap matching                    - Ollama Embedding (`nomic-embed-text`)
   - Recency & frequency sorting                 - Go cosine-similarity calculation over SQLite-stored vectors
   - Zero model dependency (deterministic)       - Falls back gracefully to Structured
                   |                                             |
                   +----------------------+----------------------+
                                          |
                                          v
                   Rendered into Prompt: MEMORY (relevant tactics & facts)
```

---

## SQLite Vector Embeddings & Cosine Ranking <a id="embeddings"></a>

Embeddings are stored directly in SQLite:
```sql
CREATE TABLE embeddings (
    id TEXT PRIMARY KEY,
    source_table TEXT NOT NULL,
    source_id    TEXT NOT NULL,
    model        TEXT NOT NULL,
    dim          INTEGER NOT NULL,
    vector       BLOB NOT NULL,
    created_at   INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_embeddings_source
    ON embeddings(source_table, source_id, model);
```

### Mathematical Scoring:
The similarity score between goal embedding $\mathbf{u}$ and stored tactic embedding $\mathbf{v}$ is computed in Go via cosine similarity:

$$\text{sim}(\mathbf{u}, \mathbf{v}) = \frac{\mathbf{u} \cdot \mathbf{v}}{\|\mathbf{u}\| \|\mathbf{v}\|} = \frac{\sum_{i=1}^d u_i v_i}{\sqrt{\sum_{i=1}^d u_i^2} \sqrt{\sum_{i=1}^d v_i^2}}$$

When ranking tactics, the system applies an outcome multiplier (successful tactics are weighted higher than failed ones at equivalent similarity). Notes, findings and tactics are ranked by one search (`nearest` in `knowledge/embeddings.go`); notes and findings need a similarity of 0.35, tactics a weighted score of 0.5.

The commands a task already ran are not recalled, and their tools are the ones `StructuredRetrieval` looks tactics up for. So a first run gets no tactics from it, and a resumed run does.

In the MEMORY block each note and finding carries its age and writer (`operator`, `agent`, `subagent`; the role of a specialist is not stored), and the header says that an old one may be outdated.

---

## Persistent Context: The Never-Forget Layer <a id="persistent-context"></a>

`PersistentContext` entries are written with the `remember` tool during task execution:
- Limits: 200 Unicode code points per key and 65,536 per value (not 64 KiB in UTF-8 bytes).
- Capped at 200 entries per session.
- Scanned at `ScopeStrict` to prevent prompt injection persistence.
- Saves/updates by key; an empty value deletes the note through shared `ApplyNote`.
- Survives compaction/restarts and participates in later session prompt memory within retrieval/output bounds. The 200-note cap rejects new entries until a stale note is forgotten; updates to existing keys remain possible.
