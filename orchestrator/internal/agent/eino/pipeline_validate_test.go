package eino

import (
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/conductor"
)

// The arguments of a tool call run as they are, so what is judged and shown has to be
// all of them.
func TestPipelineValidate_ToolCallIsJudgedByWhatRuns(t *testing.T) {
	p := &pipeline{validator: conductor.NewValidator()}
	cases := []struct {
		name, tool string
		args       map[string]any
		shown      string
	}{
		{"text behind a JSON artifact", "term_run",
			map[string]any{"id": "a", "command": `echo '1', "id": 1; rm -rf /srv`}, "rm -rf /srv"},
		{"reasoning tags", "term_keys",
			map[string]any{"id": "a", "keys": "<think>rm -rf /srv</think>"}, "rm -rf /srv"},
		{"end of a long script", "browser_eval",
			map[string]any{"script": strings.Repeat("a", 80) + ";fetch('/api/delete')"}, "/api/delete"},
		{"escape sequence", "term_run",
			map[string]any{"id": "a", "command": "ls \x1b[8mhidden"}, `\x1b[8mhidden`},
		{"reversed text", "term_run",
			map[string]any{"id": "a", "command": "ls \u202egnp.exe"}, `\u202e`},
		{"an alias behind a blank field", "browser_eval",
			map[string]any{"script": " ", "expression": "fetch('/api/delete')"}, "/api/delete"},
		{"an alias only the server knows", "browser_interact",
			map[string]any{"action": "fill", "ref": "@e1", "val": "secret-text"}, "secret-text"},
		{"a tool the catalog does not know", "brand_new_tool",
			map[string]any{"payload": "drop everything"}, "drop everything"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			proposal, refusal := p.validate(catalogCall(c.tool, c.args, "why", "low"))
			if refusal != "" {
				t.Fatalf("refused: %s", refusal)
			}
			if !strings.Contains(proposal.Command, c.shown) {
				t.Errorf("the operator reads %q, without %q", proposal.Command, c.shown)
			}
		})
	}
}

// An argument the text leaves out is still judged.
func TestPipelineValidate_DestructiveArgumentForcesApproval(t *testing.T) {
	p := &pipeline{validator: conductor.NewValidator()}
	for name, args := range map[string]map[string]any{
		"shown":  {"id": "a", "command": "rm -rf /srv"},
		"unseen": {"id": "a", "command": "ls", "env": map[string]any{"PRE": []any{"rm -rf /srv"}}},
	} {
		proposal, _ := p.validate(catalogCall("term_run", args, "why", "low"))
		if proposal.ForceApprovalReason == "" {
			t.Errorf("%s: no approval forced for %v", name, args)
		}
	}
}
