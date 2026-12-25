package eino

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
)

// skill_tool.go gives the model one playbook in full. The SKILLS index in the task
// brief names them all.

type skillViewDeps struct {
	taskRef
	skills *skill.Registry
}

type skillViewArgs struct {
	Name string `json:"name"`
}

var skillViewInfo = &schema.ToolInfo{
	Name: "skill_view",
	Desc: "Load the full playbook named in the SKILLS index (its method and steps) into your context. " +
		"Call it before a technique a playbook covers, then follow that playbook's method rather than improvising one.",
	ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"name": {Type: "string", Desc: "Exact playbook name from the SKILLS index", Required: true},
	}),
}

type skillViewTool struct{ deps skillViewDeps }

func newSkillViewTool(deps skillViewDeps) *skillViewTool { return &skillViewTool{deps: deps} }

func (st *skillViewTool) Info(_ context.Context) (*schema.ToolInfo, error) { return skillViewInfo, nil }

func (st *skillViewTool) InvokableRun(_ context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	var args skillViewArgs
	if problem := decodeArgs(argumentsInJSON, &args); problem != "" {
		return problem, nil
	}
	name := strings.TrimSpace(args.Name)
	sk, ok := st.deps.skills.Lookup(name)
	if !ok {
		return fmt.Sprintf("no playbook named %q — use an exact name from the SKILLS index", name), nil
	}
	st.deps.emit(agent.ActSkill, sk.Name, "")
	return skill.RenderBody(sk), nil
}
