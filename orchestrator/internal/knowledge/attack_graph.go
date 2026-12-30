package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/scope"
	"github.com/n0connect/yummi/orchestrator/internal/security/threatscan"
)

// GraphNode represents a deduplicated entity in the session's live Attack Graph.
type GraphNode struct {
	ID           string         `json:"id"`
	SessionID    string         `json:"session_id"`
	CanonicalKey string         `json:"canonical_key"` // e.g. "host:198.51.100.10", "port:198.51.100.10:80/tcp"
	Kind         string         `json:"kind"`          // host|domain|subdomain|ip|port|service|endpoint|parameter|credential|vulnerability|cloud_bucket|flag
	Label        string         `json:"label"`
	Status       string         `json:"status"`       // discovered|tested|exploited|ruled_out
	ScopeStatus  string         `json:"scope_status"` // in_scope|out_of_scope|unknown
	Metadata     map[string]any `json:"metadata,omitempty"`
	Source       string         `json:"source"`
	UpdatedAt    int64          `json:"updated_at"`
}

// GraphEdge represents a typed directed relationship between two GraphNodes.
type GraphEdge struct {
	ID             string `json:"id"`
	SessionID      string `json:"session_id"`
	SrcKey         string `json:"src_key"`
	Relation       string `json:"relation"` // resolves_to|exposes_port|runs_service|serves_endpoint|accepts_param|has_vuln|yields_credential|authenticates_to|pivots_to
	DstKey         string `json:"dst_key"`
	EvidenceExecID string `json:"evidence_exec_id,omitempty"`
	Source         string `json:"source"`
	CreatedAt      int64  `json:"created_at"`
}

// UpsertNode inserts or updates a deduplicated Attack Graph node.
// Host/domain/subdomain/endpoint nodes are automatically classified against the
// session's ProgramScopeRules when rules exist.
func (s *Store) UpsertNode(ctx context.Context, n GraphNode) error {
	n.SessionID = strings.TrimSpace(n.SessionID)
	n.CanonicalKey = strings.ToLower(strings.TrimSpace(n.CanonicalKey))
	n.Kind = strings.ToLower(strings.TrimSpace(n.Kind))
	n.Label = strings.TrimSpace(n.Label)
	if n.SessionID == "" || n.CanonicalKey == "" || n.Kind == "" {
		return apperr.New(apperr.NoteInvalid, "graph node requires session_id, canonical_key, and kind")
	}
	if n.Label == "" {
		n.Label = n.CanonicalKey
	}
	if threatscan.FirstThreatMessage(n.CanonicalKey+"\n"+n.Label, threatscan.ScopeStrict) != "" {
		return apperr.New(apperr.NoteInvalid, "graph node rejected by threat scan")
	}
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.Status == "" {
		n.Status = "discovered"
	}
	if n.Source == "" {
		n.Source = "agent"
	}
	if n.ScopeStatus == "" {
		n.ScopeStatus = s.inferScopeStatus(ctx, n.SessionID, n.Kind, n.Label)
	}
	if n.UpdatedAt == 0 {
		n.UpdatedAt = time.Now().Unix()
	}
	metaBytes := []byte("{}")
	if len(n.Metadata) > 0 {
		if b, err := json.Marshal(n.Metadata); err == nil {
			metaBytes = b
		}
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO graph_nodes(id,session_id,canonical_key,kind,label,status,scope_status,metadata_json,source,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(session_id,canonical_key) DO UPDATE SET
		   kind=excluded.kind,
		   label=CASE WHEN length(excluded.label) > length(graph_nodes.label) THEN excluded.label ELSE graph_nodes.label END,
		   status=CASE
		     WHEN excluded.status IN ('exploited','ruled_out') THEN excluded.status
		     WHEN excluded.status = 'tested' AND graph_nodes.status = 'discovered' THEN 'tested'
		     ELSE graph_nodes.status
		   END,
		   scope_status=CASE WHEN excluded.scope_status != 'unknown' THEN excluded.scope_status ELSE graph_nodes.scope_status END,
		   metadata_json=CASE WHEN excluded.metadata_json != '{}' THEN excluded.metadata_json ELSE graph_nodes.metadata_json END,
		   source=excluded.source,
		   updated_at=excluded.updated_at`,
		n.ID, n.SessionID, n.CanonicalKey, n.Kind, n.Label, n.Status, n.ScopeStatus, string(metaBytes), n.Source, n.UpdatedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "upsert graph node")
	}
	return nil
}

func (s *Store) inferScopeStatus(ctx context.Context, sessionID, kind, label string) string {
	host := ""
	switch kind {
	case "domain", "subdomain", "host", "ip":
		host = label
	case "endpoint":
		if u, err := url.Parse(label); err == nil && u.Hostname() != "" {
			host = u.Hostname()
		}
	}
	if host == "" {
		return "unknown"
	}
	rules, err := s.ListScopeRules(ctx, sessionID)
	if err != nil || len(rules) == 0 {
		return "unknown"
	}
	verdict := ClassifyScope(rules, host)
	if verdict.InScope {
		return "in_scope"
	}
	return "out_of_scope"
}

// UpsertEdge inserts a directed edge between two canonical keys (idempotent).
func (s *Store) UpsertEdge(ctx context.Context, e GraphEdge) error {
	e.SessionID = strings.TrimSpace(e.SessionID)
	e.SrcKey = strings.ToLower(strings.TrimSpace(e.SrcKey))
	e.Relation = strings.ToLower(strings.TrimSpace(e.Relation))
	e.DstKey = strings.ToLower(strings.TrimSpace(e.DstKey))
	if e.SessionID == "" || e.SrcKey == "" || e.Relation == "" || e.DstKey == "" {
		return apperr.New(apperr.NoteInvalid, "graph edge requires session_id, src_key, relation, and dst_key")
	}
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.Source == "" {
		e.Source = "agent"
	}
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO graph_edges(id,session_id,src_key,relation,dst_key,evidence_exec_id,source,created_at)
		 VALUES(?,?,?,?,?,?,?,?)
		 ON CONFLICT(session_id,src_key,relation,dst_key) DO UPDATE SET
		   evidence_exec_id=CASE WHEN excluded.evidence_exec_id != '' THEN excluded.evidence_exec_id ELSE graph_edges.evidence_exec_id END`,
		e.ID, e.SessionID, e.SrcKey, e.Relation, e.DstKey, e.EvidenceExecID, e.Source, e.CreatedAt)
	if err != nil {
		return apperr.Wrap(apperr.StoreWrite, err, "upsert graph edge")
	}
	return nil
}

// ListGraphNodes lists nodes for a session, optionally filtered by kind and/or status.
func (s *Store) ListGraphNodes(sessionID, kind, status string) []GraphNode {
	query := `SELECT id,session_id,canonical_key,kind,label,status,scope_status,metadata_json,source,updated_at
		FROM graph_nodes WHERE session_id=?`
	args := []any{sessionID}
	if kind != "" {
		query += " AND kind=?"
		args = append(args, strings.ToLower(strings.TrimSpace(kind)))
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, strings.ToLower(strings.TrimSpace(status)))
	}
	query += " ORDER BY updated_at DESC LIMIT 200"
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []GraphNode
	for rows.Next() {
		var n GraphNode
		var meta string
		if err := rows.Scan(&n.ID, &n.SessionID, &n.CanonicalKey, &n.Kind, &n.Label, &n.Status, &n.ScopeStatus, &meta, &n.Source, &n.UpdatedAt); err != nil {
			continue
		}
		decodeColumn(meta, &n.Metadata, "graph node metadata")
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return out
	}
	return out
}

// ListGraphEdges lists all directed edges for a session (bounded to 500).
func (s *Store) ListGraphEdges(sessionID string) []GraphEdge {
	rows, err := s.db.Query(
		`SELECT id,session_id,src_key,relation,dst_key,evidence_exec_id,source,created_at
		 FROM graph_edges WHERE session_id=? ORDER BY created_at DESC LIMIT 500`, sessionID)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []GraphEdge
	for rows.Next() {
		var e GraphEdge
		if err := rows.Scan(&e.ID, &e.SessionID, &e.SrcKey, &e.Relation, &e.DstKey, &e.EvidenceExecID, &e.Source, &e.CreatedAt); err != nil {
			continue
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return out
	}
	return out
}

// FindAttackPaths finds shortest directed paths between fromKey and toKey using
// in-memory BFS over the session's edges (fast and cycle-safe without recursive SQL).
func (s *Store) FindAttackPaths(sessionID, fromKey, toKey string, maxDepth int) [][]string {
	fromKey = strings.ToLower(strings.TrimSpace(fromKey))
	toKey = strings.ToLower(strings.TrimSpace(toKey))
	if fromKey == "" || toKey == "" {
		return nil
	}
	if maxDepth <= 0 || maxDepth > 8 {
		maxDepth = 5
	}
	edges := s.ListGraphEdges(sessionID)
	adj := make(map[string][]GraphEdge, len(edges))
	for _, e := range edges {
		adj[e.SrcKey] = append(adj[e.SrcKey], e)
	}
	type state struct {
		node  string
		path  []string
		depth int
	}
	queue := []state{{node: fromKey, path: []string{fromKey}, depth: 0}}
	visited := map[string]bool{fromKey: true}
	var found [][]string
	for len(queue) > 0 && len(found) < 5 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		for _, e := range adj[cur.node] {
			step := fmt.Sprintf("-[%s]-> %s", e.Relation, e.DstKey)
			nextPath := append(append([]string(nil), cur.path...), step)
			if e.DstKey == toKey {
				found = append(found, nextPath)
				continue
			}
			if !visited[e.DstKey] {
				visited[e.DstKey] = true
				queue = append(queue, state{node: e.DstKey, path: nextPath, depth: cur.depth + 1})
			}
		}
	}
	return found
}

// RenderGraphSummary renders a compact Attack Surface digest for the task brief,
// highlighting untried leads, exploited/vulnerable nodes, and out-of-scope warnings.
func (s *Store) RenderGraphSummary(sessionID string, maxChars int) string {
	if s == nil || sessionID == "" {
		return ""
	}
	nodes := s.ListGraphNodes(sessionID, "", "")
	if len(nodes) == 0 {
		return ""
	}
	edges := s.ListGraphEdges(sessionID)
	if maxChars <= 0 {
		maxChars = 1400
	}
	var b strings.Builder
	fmt.Fprintf(&b, "ATTACK SURFACE MAP (%d nodes, %d edges — query with map_query, update with map_record):\n", len(nodes), len(edges))
	var untried, vulns, outOfScope []string
	for _, n := range nodes {
		if n.ScopeStatus == "out_of_scope" {
			outOfScope = append(outOfScope, n.CanonicalKey)
			continue
		}
		if n.Kind == "vulnerability" || n.Status == "exploited" {
			vulns = append(vulns, fmt.Sprintf("%s (%s, %s)", n.Label, n.Kind, n.Status))
		} else if n.Status == "discovered" && len(untried) < 8 {
			untried = append(untried, fmt.Sprintf("%s [%s]", n.Label, n.Kind))
		}
	}
	if len(vulns) > 0 {
		fmt.Fprintf(&b, "  Confirmed/Vulnerable: %s\n", strings.Join(vulns[:min(len(vulns), 5)], "; "))
	}
	if len(untried) > 0 {
		fmt.Fprintf(&b, "  Untried leads: %s\n", strings.Join(untried, ", "))
	}
	if len(outOfScope) > 0 {
		fmt.Fprintf(&b, "  OUT OF PROGRAM SCOPE (do not test): %s\n", strings.Join(outOfScope[:min(len(outOfScope), 5)], ", "))
	}
	out := b.String()
	if len(out) > maxChars {
		return out[:maxChars] + "…\n"
	}
	return out
}

var (
	nmapPortRe           = regexp.MustCompile(`(?m)^(\d{1,5})/(tcp|udp)\s+open\s+(\S+)(?:\s+(.*))?$`)
	nucleiHitRe          = regexp.MustCompile(`(?m)^\[([a-zA-Z0-9._:-]+)\]\s+\[([^\]]+)\]\s+\[(info|low|medium|high|critical)\]\s+(\S+)`)
	httpURLHitRe         = regexp.MustCompile(`https?://[a-zA-Z0-9._-]+(?::\d{1,5})?(?:/[^\s"'<>]*)?`)
	sandboxControlPrefix = netip.MustParsePrefix("172.20.0.0/24")
)

// isLocalSandboxAddress reports whether host refers to the sandbox's own
// loopback or Yummi's internal Docker control subnet (172.20.0.0/24) so
// self-introspection never pollutes the engagement's Attack Graph.
func isLocalSandboxAddress(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || h == "localhost.localdomain" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	return addr.IsLoopback() || addr.IsUnspecified() || sandboxControlPrefix.Contains(addr)
}

// IngestToolOutput deterministically parses structured discoveries from common
// pentest tool outputs (nmap, nuclei, httpx/whatweb/gobuster/ffuf) into the
// live Attack Graph and syncs them into the legacy ASM assets tree.
func (s *Store) IngestToolOutput(ctx context.Context, sessionID, command, output, source string) {
	if s == nil || sessionID == "" || strings.TrimSpace(output) == "" {
		return
	}
	if source == "" {
		source = "agent"
	}
	target := scope.ExtractTarget(command)
	if isLocalSandboxAddress(target) {
		target = ""
	}
	if target != "" {
		_ = s.UpsertNode(ctx, GraphNode{
			SessionID: sessionID, CanonicalKey: "host:" + strings.ToLower(target), Kind: "host", Label: target, Source: source,
		})
	}
	s.ingestNmapPorts(ctx, sessionID, target, output, source)
	s.ingestNucleiHits(ctx, sessionID, target, output, source)
	s.ingestHTTPEndpoints(ctx, sessionID, command, output, source)
}

func (s *Store) ingestNmapPorts(ctx context.Context, sessionID, target, output, source string) {
	if target == "" {
		return
	}
	matches := nmapPortRe.FindAllStringSubmatch(output, 40)
	if len(matches) == 0 {
		return
	}
	hostKey := "host:" + strings.ToLower(target)
	hostAsset, _ := s.SaveAsset(ctx, AssetNode{SessionID: sessionID, Type: AssetIP, Value: target})
	for _, m := range matches {
		portProto := m[1] + "/" + m[2]
		label := portProto + " " + strings.TrimSpace(m[3])
		if banner := strings.TrimSpace(m[4]); banner != "" {
			label += " (" + banner + ")"
		}
		portKey := fmt.Sprintf("port:%s:%s", strings.ToLower(target), portProto)
		_ = s.UpsertNode(ctx, GraphNode{
			SessionID: sessionID, CanonicalKey: portKey, Kind: "port", Label: label, Source: source,
		})
		_ = s.UpsertEdge(ctx, GraphEdge{
			SessionID: sessionID, SrcKey: hostKey, Relation: "exposes_port", DstKey: portKey, Source: source,
		})
		if hostAsset.ID != "" {
			_, _ = s.SaveAsset(ctx, AssetNode{
				SessionID: sessionID, ParentID: hostAsset.ID, Type: AssetPort, Value: label,
			})
		}
	}
}

func (s *Store) ingestNucleiHits(ctx context.Context, sessionID, target, output, source string) {
	for _, m := range nucleiHitRe.FindAllStringSubmatch(output, 20) {
		tpl, sev, hitTarget := m[1], strings.ToLower(m[3]), m[4]
		vulnKey := fmt.Sprintf("vuln:%s:%s", strings.ToLower(tpl), strings.ToLower(hitTarget))
		_ = s.UpsertNode(ctx, GraphNode{
			SessionID: sessionID, CanonicalKey: vulnKey, Kind: "vulnerability",
			Label: fmt.Sprintf("[%s] %s on %s", sev, tpl, hitTarget), Source: source,
		})
		if target != "" {
			_ = s.UpsertEdge(ctx, GraphEdge{
				SessionID: sessionID, SrcKey: "host:" + strings.ToLower(target), Relation: "has_vuln", DstKey: vulnKey, Source: source,
			})
		}
	}
}

func isWebReconCommand(command string) bool {
	cmdLow := strings.ToLower(command)
	for _, tool := range []string{"httpx", "whatweb", "gobuster", "ffuf", "katana", "browser_open"} {
		if strings.Contains(cmdLow, tool) {
			return true
		}
	}
	return false
}

func (s *Store) ingestHTTPEndpoints(ctx context.Context, sessionID, command, output, source string) {
	if !isWebReconCommand(command) {
		return
	}
	seen := make(map[string]bool)
	for _, rawURL := range httpURLHitRe.FindAllString(output, 25) {
		u, err := url.Parse(rawURL)
		if err != nil || u.Hostname() == "" || isLocalSandboxAddress(u.Hostname()) {
			continue
		}
		clean := u.Scheme + "://" + u.Host + u.Path
		if seen[clean] {
			continue
		}
		seen[clean] = true
		epKey := "endpoint:" + strings.ToLower(clean)
		hostKey := "host:" + strings.ToLower(u.Hostname())
		_ = s.UpsertNode(ctx, GraphNode{
			SessionID: sessionID, CanonicalKey: hostKey, Kind: "host", Label: u.Hostname(), Source: source,
		})
		_ = s.UpsertNode(ctx, GraphNode{
			SessionID: sessionID, CanonicalKey: epKey, Kind: "endpoint", Label: clean, Source: source,
		})
		_ = s.UpsertEdge(ctx, GraphEdge{
			SessionID: sessionID, SrcKey: hostKey, Relation: "serves_endpoint", DstKey: epKey, Source: source,
		})
	}
}

// SearchMemory searches persistent notes, findings, and procedural tactics for
// on-demand recall. Findings of other sessions come only for the one host that
// targetFilter names, see sharedHost.
func (s *Store) SearchMemory(ctx context.Context, sessionID, query, targetFilter string, limit int) []MemoryItem {
	if s == nil {
		return nil
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []MemoryItem
	out = s.appendMatchingContexts(out, sessionID, q, limit)
	out = s.appendMatchingFindings(ctx, out, sessionID, q, sharedHost(targetFilter), limit)
	out = s.appendMatchingTactics(out, q, limit)
	return out
}

func (s *Store) appendMatchingContexts(out []MemoryItem, sessionID, q string, limit int) []MemoryItem {
	for _, pc := range s.ListContexts(sessionID) {
		if len(out) >= limit {
			return out
		}
		if q != "" && !strings.Contains(strings.ToLower(pc.Key+" "+pc.Value), q) {
			continue
		}
		out = append(out, MemoryItem{
			Kind: "context", Text: fmt.Sprintf("[%s] %s", pc.Key, pc.Value),
			RecordedAt: pc.UpdatedAt, Author: pc.Origin,
		})
	}
	return out
}

// sharedHost returns the host whose findings one session may read from another, or ""
// when target names none. Sessions belong to different clients, so a word, a pattern
// or a private address, which is another machine at every client, opens nothing.
func sharedHost(target string) string {
	host := scope.Host(target)
	if !scope.Global(host) {
		return ""
	}
	return host
}

// about reports whether f is about host and nothing else: its text may name no other
// host. A finding of an earlier release has no target, so its text has to name host.
func about(f Finding, host string) bool {
	text := f.Title + "\n" + f.Description + "\n" + f.Evidence
	known := f.Target == host || f.Target == "" && slices.Contains(scope.HostsInText(text), host)
	return known && scope.MentionsOnly(text, host)
}

func (s *Store) appendMatchingFindings(ctx context.Context, out []MemoryItem, sessionID, q, host string, limit int) []MemoryItem {
	if len(out) >= limit {
		return out
	}
	findingSQL := "SELECT " + findingColumns + " FROM findings p WHERE (p.session_id=?"
	args := []any{sessionID}
	if host != "" {
		findingSQL += ` OR p.target=? OR (p.target='' AND
			INSTR(LOWER(p.title || ' ' || COALESCE(p.description,'') || ' ' || COALESCE(p.evidence,'')), ?) > 0)`
		args = append(args, host, host)
	}
	findingSQL += ") ORDER BY p.created_at DESC LIMIT 50"
	rows, err := s.db.QueryContext(ctx, findingSQL, args...)
	for _, f := range listRows(rows, err, "search findings", scanFinding) {
		if len(out) >= limit {
			return out
		}
		if f.SessionID != sessionID && !about(f, host) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(f.Title+" "+f.Description+" "+f.Evidence), q) {
			continue
		}
		scopeTag := ""
		if f.SessionID != sessionID {
			scopeTag = " [prior session]"
		}
		out = append(out, MemoryItem{
			Kind:       "finding",
			Text:       fmt.Sprintf("[%s/%s]%s %s — %s", strings.ToUpper(f.Severity), f.Verdict, scopeTag, f.Title, f.Evidence),
			RecordedAt: f.CreatedAt,
			Author:     f.Source,
		})
	}
	return out
}

func (s *Store) appendMatchingTactics(out []MemoryItem, q string, limit int) []MemoryItem {
	for _, t := range s.ListTactics("", 50) {
		if len(out) >= limit {
			return out
		}
		if t.Outcome != OutcomeWorked {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(t.Tool+" "+t.CommandPattern+" "+t.Note), q) {
			continue
		}
		out = append(out, MemoryItem{
			Kind:       "tactic",
			Text:       fmt.Sprintf("%s (worked %dx)", t.CommandPattern, max(t.HitCount, 1)),
			RecordedAt: t.LastUsedAt,
		})
	}
	return out
}
