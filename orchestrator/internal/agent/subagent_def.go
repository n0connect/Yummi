package agent

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

// MaxRouteChars bounds SubAgentDef.Route.
const MaxRouteChars = 80

// SubAgentDef is a declarative specialist definition loaded from
// persona/<v>/subagents/*.yaml. Each becomes a runner of its own: the same
// loop, specialized by this persona and scoped to these skills, sharing the
// orchestrator's Store and Knowledge.
type SubAgentDef struct {
	Role       string   `yaml:"role"`
	Identity   string   `yaml:"identity"`
	Principles string   `yaml:"principles"`
	Planning   string   `yaml:"planning"`
	Skills     []string `yaml:"skills"`
	ToolGroups []string `yaml:"tool_groups,omitempty"`
	// Route says when to hand a subtask to this role, from the delegator's point
	// of view. It is the only text about the role in the handoff tool, which every
	// model call carries, so it is bounded by MaxRouteChars. Optional: a role
	// without one is listed by its bare name.
	Route string `yaml:"route"`
}

// Persona returns the model-facing persona for this sub-agent role.
func (d SubAgentDef) Persona() AgentPersona {
	return AgentPersona{Identity: d.Identity, Principles: d.Principles, Planning: d.Planning}
}

// LoadSubAgentDefs reads every *.yaml in dir as one sub-agent definition. A faulty
// definition drops only its own role, never the others: a file that fails to read
// or parse or lacks role/identity is skipped with a warning, and one with a route
// that is too long or with a skill that hasSkill does not know is left out with
// its error code. A missing directory yields an empty set (delegation simply
// disabled).
func LoadSubAgentDefs(dir string, hasSkill func(name string) bool) ([]SubAgentDef, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, apperr.Wrap(apperr.PersonaInvalid, err, "subagents: read dir %s", dir)
	}
	var defs []SubAgentDef
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			slog.Warn("subagents: read failed, skipping", "file", path, "error", rerr)
			continue
		}
		var d SubAgentDef
		if uerr := yaml.Unmarshal(b, &d); uerr != nil {
			slog.Warn("subagents: parse failed, skipping", "file", path, "error", uerr)
			continue
		}
		if strings.TrimSpace(d.Role) == "" || strings.TrimSpace(d.Identity) == "" {
			slog.Warn("subagents: missing role or identity, skipping", "file", path)
			continue
		}
		if err := d.validate(hasSkill); err != nil {
			logging.Failure("subagents: role left out", err, "file", path)
			continue
		}
		defs = append(defs, d)
	}
	return defs, nil
}

// validate checks the rules that a shipped definition must not break.
func (d SubAgentDef) validate(hasSkill func(string) bool) error {
	if n := utf8.RuneCountInString(d.Route); n > MaxRouteChars {
		return apperr.New(apperr.RoleRouteTooLong, "subagents: role %s: route has %d characters, at most %d are allowed", d.Role, n, MaxRouteChars)
	}
	for _, name := range d.Skills {
		if !hasSkill(name) {
			return apperr.New(apperr.RoleSkillUnknown, "subagents: role %s names the skill %s, which does not exist", d.Role, name)
		}
	}
	return nil
}
