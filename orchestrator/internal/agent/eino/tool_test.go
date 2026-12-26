package eino

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// The schemas come from Go types, so what a model has to send is checked here.
func TestToolSchemas(t *testing.T) {
	required := map[tool.InvokableTool][]string{
		newRunCommandTool(nil):            {"command", "rationale", "risk_level"},
		newRunPentestTool(nil):            {"args", "rationale", "risk_level", "tool"},
		newSearchPentestToolsTool(nil):    nil,
		newRememberTool(rememberDeps{}):   {"key", "value"},
		newSkillViewTool(skillViewDeps{}): {"name"},
		newAskOperatorTool(nil):           {"question"},
		newFinishTool(nil):                {"summary"},
		newUpdatePlanTool(nil, ""):        {"reason", "steps"},
		newReportProgressTool(taskRef{}):  {"next", "status"},
		newHandoffTool(handoffDeps{subAgents: map[string]*Runner{"web": {}}}): nil,
	}
	for tl, want := range required {
		info, err := tl.Info(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		s, err := info.ToJSONSchema()
		if err != nil {
			t.Fatalf("%s: %v", info.Name, err)
		}
		got := slices.Sorted(slices.Values(s.Required))
		if s.Type != "object" || !slices.Equal(got, want) {
			t.Errorf("%s: type %q, required %v, want %v", info.Name, s.Type, got, want)
		}
		text, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, unwanted := range []string{"additionalProperties", "$schema", "$ref"} {
			if strings.Contains(string(text), unwanted) {
				t.Errorf("%s: schema has %s, which some model servers refuse: %s", info.Name, unwanted, text)
			}
		}
	}
}

func TestToolArgumentsThatCannotBeRead(t *testing.T) {
	answer, err := newSkillViewTool(skillViewDeps{}).InvokableRun(context.Background(), `{"name":`)
	if err != nil || !strings.Contains(answer, "invalid tool call arguments") {
		t.Errorf("answer = %q, err = %v; want the model to be told", answer, err)
	}
	_, err = newFinishTool(&capture[report]{}).InvokableRun(context.Background(), `{"summary":`)
	if apperr.CodeOf(err) != apperr.AgentReplyInvalid {
		t.Errorf("err = %v; an unreadable finish must not complete the task", err)
	}
}
