package eino

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"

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
	Name string `json:"name" jsonschema_description:"Exact playbook name from the SKILLS index"`
}

var skillViewInfo = toolInfo[skillViewArgs]("skill_view",
	"Load the full playbook named in the SKILLS index (its method and steps) into your context. "+
		"Call it before a technique a playbook covers, then follow that playbook's method rather than improvising one.")

func newSkillViewTool(deps skillViewDeps) tool.InvokableTool {
	return newTool(skillViewInfo, func(_ context.Context, args skillViewArgs) (string, error) {
		name := strings.TrimSpace(args.Name)
		sk, ok := deps.skills.Lookup(name)
		if !ok {
			return fmt.Sprintf("no playbook named %q — use an exact name from the SKILLS index", name), nil
		}
		deps.emit(agent.ActSkill, sk.Name, "")
		return skill.RenderBody(sk), nil
	})
}
