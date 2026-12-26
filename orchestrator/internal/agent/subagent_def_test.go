package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
)

func TestLoadSubAgentDefs_AllBuiltinSubAgents(t *testing.T) {
	// From orchestrator module root, ../persona/v0.1/subagents
	dir := filepath.Join("..", "..", "..", "persona", "v0.1", "subagents")
	skills, err := skill.LoadDir(filepath.Join(dir, "..", "skills"))
	if err != nil {
		t.Fatalf("skill.LoadDir: %v", err)
	}
	named := make(map[string]bool)
	for _, s := range skills.All() {
		named[s.Name] = false
	}
	defs, err := LoadSubAgentDefs(dir, func(name string) bool { _, ok := named[name]; return ok })
	if err != nil {
		t.Fatalf("LoadSubAgentDefs(%q): %v", dir, err)
	}

	if len(defs) == 0 {
		t.Fatalf("expected subagent definitions to load, got 0 from %s", dir)
	}

	expectedRoles := map[string]bool{
		"exploiter":                 false,
		"osint":                     false,
		"recon":                     false,
		"reverser":                  false,
		"source-analysis":           false,
		"web":                       false,
		"api-hunter":                false,
		"js-miner":                  false,
		"auth-auditor":              false,
		"cloud-recon":               false,
		"ad-operator":               false,
		"privesc-operator":          false,
		"pivot-operator":            false,
		"windows-operator":          false,
		"container-operator":        false,
		"cloud-operator":            false,
		"protocol-auditor":          false,
		"logic-hunter":              false,
		"token-specialist":          false,
		"ci-cd-auditor":             false,
		"evasion-specialist":        false,
		"cache-specialist":          false,
		"sso-saml-specialist":       false,
		"k8s-operator":              false,
		"modern-api-specialist":     false,
		"ai-redteam-operator":       false,
		"lfi-traversal-specialist":  false,
		"baas-cloud-auditor":        false,
		"kerberos-specialist":       false,
		"perimeter-operator":        false,
		"database-specialist":       false,
		"info-leak-hunter":          false,
		"mitm-operator":             false,
		"exploit-chain-specialist":  false,
		"poc-validator":             false,
		"detection-engineer":        false,
		"adcs-specialist":           false,
		"cloud-iam-pivoter":         false,
		"mobile-app-hunter":         false,
		"wireless-rf-operator":      false,
		"deser-gadget-hunter":       false,
		"supply-chain-auditor":      false,
		"cloud-privesc-specialist":  false,
		"iot-firmware-analyst":      false,
		"saas-identity-specialist":  false,
		"spa-hunter":                false,
		"rf-sdr-specialist":         false,
		"memory-analyst":            false,
		"email-security-specialist": false,
		"apt-emulation-operator":    false,
		"dfir-investigator":         false,
		"smart-spray-operator":      false,
	}

	for _, d := range defs {
		if d.Role == "" {
			t.Errorf("subagent has empty role: %+v", d)
		}
		if d.Identity == "" {
			t.Errorf("subagent %q has empty identity", d.Role)
		}
		if d.Route == "" {
			t.Errorf("subagent %q has no routing text", d.Role)
		}
		for _, name := range d.Skills {
			named[name] = true
		}
		if _, ok := expectedRoles[d.Role]; ok {
			expectedRoles[d.Role] = true
		}
	}

	for name, used := range named {
		if !used {
			t.Errorf("no role uses the skill %q", name)
		}
	}

	for role, found := range expectedRoles {
		if !found {
			t.Errorf("expected subagent role %q was not loaded", role)
		}
	}
}

func TestLoadSubAgentDefsRefusesALongRoute(t *testing.T) {
	for chars, want := range map[int]*apperr.Code{MaxRouteChars: nil, MaxRouteChars + 1: apperr.RoleRouteTooLong} {
		_, err := LoadSubAgentDefs(roleDir(t, "role: web\nidentity: i\nroute: "+strings.Repeat("é", chars)+"\n"), func(string) bool { return false })
		switch {
		case want == nil && err != nil:
			t.Errorf("%d characters: %v", chars, err)
		case want != nil && apperr.CodeOf(err) != want:
			t.Errorf("%d characters: error = %v, want %v", chars, err, want)
		}
	}
}

func TestLoadSubAgentDefsRefusesAnUnknownSkill(t *testing.T) {
	dir := roleDir(t, "role: web\nidentity: i\nskills:\n  - recon\n  - ghost\n")
	_, err := LoadSubAgentDefs(dir, func(name string) bool { return name == "recon" })
	if apperr.CodeOf(err) != apperr.RoleSkillUnknown {
		t.Fatalf("error = %v, want %v", err, apperr.RoleSkillUnknown)
	}
	if !strings.Contains(err.Error(), "web") || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("error must name the role and the skill: %v", err)
	}
}

// roleDir is a directory that holds one role definition.
func roleDir(t *testing.T, definition string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "role.yaml"), []byte(definition), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
