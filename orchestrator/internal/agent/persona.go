package agent

import (
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// AgentPersona is the document-driven, model-facing persona for the autonomous
// loop. Who Yummi is and how it reasons lives in the persona document and is
// never hard-coded in Go; the code only adds how the tools are to be used.
type AgentPersona struct {
	Identity   string `yaml:"identity"`
	Principles string `yaml:"principles"`
	Planning   string `yaml:"planning"`
}

// LoadAgentPersona reads agent.yaml from the persona directory. The identity is
// required; an empty or missing document is an error so the agent never falls
// back to silently hard-coded behavior.
func LoadAgentPersona(dir string) (AgentPersona, error) {
	path := filepath.Join(dir, "agent.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		return AgentPersona{}, apperr.Wrap(apperr.PersonaInvalid, err, "load agent persona %s", path)
	}
	var p AgentPersona
	if err := yaml.Unmarshal(b, &p); err != nil {
		return AgentPersona{}, apperr.Wrap(apperr.PersonaInvalid, err, "parse agent persona %s", path)
	}
	if strings.TrimSpace(p.Identity) == "" {
		return AgentPersona{}, apperr.New(apperr.PersonaInvalid, "agent persona: identity is empty")
	}
	return p, nil
}
