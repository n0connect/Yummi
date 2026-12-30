package eino

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
)

// ── map_record ──────────────────────────────────────────────────────────

type mapRecordArgs struct {
	CanonicalKey string `json:"canonical_key" jsonschema_description:"Unique node key, e.g. 'host:10.0.0.5', 'credential:admin', 'endpoint:http://10.0.0.5/admin'"`
	Kind         string `json:"kind" jsonschema_description:"Node kind: host, domain, subdomain, ip, port, service, endpoint, parameter, credential, vulnerability, cloud_bucket, or flag"`
	Label        string `json:"label" jsonschema_description:"Human-readable description of this node"`
	Status       string `json:"status,omitempty" jsonschema_description:"Node status: discovered (default), tested, exploited, or ruled_out"`
	Relation     string `json:"relation,omitempty" jsonschema_description:"Optional edge relation from canonical_key to target_key, e.g. authenticates_to, has_vuln, pivots_to, yields_credential"`
	TargetKey    string `json:"target_key,omitempty" jsonschema_description:"Destination canonical_key when recording a directed edge"`
}

var mapRecordInfo = toolInfo[mapRecordArgs]("map_record",
	"Record or update a node or directed relationship in the session Attack Surface Map (world model). "+
		"Use this to mark tested/ruled-out leads so neither you nor specialists repeat work, or to link credentials, vulnerabilities, and pivot targets.")

func newMapRecordTool(ref taskRef, ks *knowledge.Store, origin string) tool.InvokableTool {
	return newTool(mapRecordInfo, func(ctx context.Context, args mapRecordArgs) (string, error) {
		if ks == nil {
			return "attack graph store is unavailable", nil
		}
		if err := ks.UpsertNode(ctx, knowledge.GraphNode{
			SessionID:    ref.sessionID,
			CanonicalKey: args.CanonicalKey,
			Kind:         args.Kind,
			Label:        args.Label,
			Status:       args.Status,
			Source:       origin,
		}); err != nil {
			return "map_record rejected: " + err.Error(), nil
		}
		if strings.TrimSpace(args.Relation) != "" && strings.TrimSpace(args.TargetKey) != "" {
			if err := ks.UpsertEdge(ctx, knowledge.GraphEdge{
				SessionID: ref.sessionID,
				SrcKey:    args.CanonicalKey,
				Relation:  args.Relation,
				DstKey:    args.TargetKey,
				Source:    origin,
			}); err != nil {
				return "map_record edge rejected: " + err.Error(), nil
			}
			return fmt.Sprintf("recorded node %s and edge %s -[%s]-> %s", args.CanonicalKey, args.CanonicalKey, args.Relation, args.TargetKey), nil
		}
		return fmt.Sprintf("recorded node %s (%s, status=%s)", args.CanonicalKey, args.Kind, orElse(args.Status, "discovered")), nil
	})
}

// ── map_query ───────────────────────────────────────────────────────────

type mapQueryArgs struct {
	Kind    string `json:"kind,omitempty" jsonschema_description:"Optional filter by node kind (host, port, endpoint, vulnerability, credential, etc.)"`
	Status  string `json:"status,omitempty" jsonschema_description:"Optional filter by status: discovered, tested, exploited, ruled_out"`
	FromKey string `json:"from_key,omitempty" jsonschema_description:"Optional source canonical_key for BFS attack-path lookup (requires to_key)"`
	ToKey   string `json:"to_key,omitempty" jsonschema_description:"Optional destination canonical_key for BFS attack-path lookup"`
}

var mapQueryInfo = toolInfo[mapQueryArgs]("map_query",
	"Query the session Attack Surface Map for discovered/untried leads, confirmed vulnerabilities, or directed attack paths between two nodes.")

func newMapQueryTool(ref taskRef, ks *knowledge.Store) tool.InvokableTool {
	return newTool(mapQueryInfo, func(_ context.Context, args mapQueryArgs) (string, error) {
		if ks == nil {
			return "attack graph store is unavailable", nil
		}
		if strings.TrimSpace(args.FromKey) != "" && strings.TrimSpace(args.ToKey) != "" {
			paths := ks.FindAttackPaths(ref.sessionID, args.FromKey, args.ToKey, 6)
			if len(paths) == 0 {
				return fmt.Sprintf("no directed attack path found from %s to %s", args.FromKey, args.ToKey), nil
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Found %d path(s) from %s to %s:\n", len(paths), args.FromKey, args.ToKey)
			for i, p := range paths {
				fmt.Fprintf(&b, "%d. %s\n", i+1, strings.Join(p, " "))
			}
			return b.String(), nil
		}
		nodes := ks.ListGraphNodes(ref.sessionID, args.Kind, args.Status)
		if len(nodes) == 0 {
			return "no attack-surface nodes match that filter yet", nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Attack surface nodes (%d):\n", len(nodes))
		for _, n := range nodes[:min(len(nodes), 30)] {
			scopeNote := ""
			if n.ScopeStatus != "" && n.ScopeStatus != "unknown" {
				scopeNote = ", scope=" + n.ScopeStatus
			}
			fmt.Fprintf(&b, "- %s [%s | %s%s]: %s\n", n.CanonicalKey, n.Kind, n.Status, scopeNote, n.Label)
		}
		return b.String(), nil
	})
}

// ── memory_search ───────────────────────────────────────────────────────

type memorySearchArgs struct {
	Query  string `json:"query" jsonschema_description:"Keyword or topic to search across notes, findings, and worked tactics"`
	Target string `json:"target,omitempty" jsonschema_description:"Optional public IP, hostname or URL: also recalls findings of earlier sessions on exactly this host. Private addresses recall nothing from other sessions"`
	Limit  int    `json:"limit,omitempty" jsonschema_description:"Max results to return (default 8, max 20)"`
}

var memorySearchInfo = toolInfo[memorySearchArgs]("memory_search",
	"Search persistent notes, session and cross-session target findings, and worked command tactics on demand mid-task.")

func newMemorySearchTool(ref taskRef, ks *knowledge.Store) tool.InvokableTool {
	return newTool(memorySearchInfo, func(ctx context.Context, args memorySearchArgs) (string, error) {
		if ks == nil {
			return "knowledge store is unavailable", nil
		}
		items := ks.SearchMemory(ctx, ref.sessionID, args.Query, args.Target, args.Limit)
		if len(items) == 0 {
			return "no matching memory entries found", nil
		}
		ref.emit(agent.ActMemory, "On-demand memory search: "+strings.TrimSpace(args.Query), "")
		return formatMemory(items, 3200, time.Now()), nil
	})
}
