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

	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) == 0 || len(defs) != len(files) {
		t.Fatalf("loaded %d roles from %d files in %s: a shipped role was left out", len(defs), len(files), dir)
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

func TestLoadSubAgentDefsLeavesOutARoleWithALongRoute(t *testing.T) {
	for chars, kept := range map[int]bool{MaxRouteChars: true, MaxRouteChars + 1: false} {
		definition := "role: web\nidentity: i\nroute: " + strings.Repeat("é", chars) + "\n"
		assertRolesLoaded(t, definition, kept)
	}
}

func TestLoadSubAgentDefsLeavesOutARoleWithAnUnknownSkill(t *testing.T) {
	assertRolesLoaded(t, "role: web\nidentity: i\nskills:\n  - recon\n  - ghost\n", false)
}

func TestSubAgentDefValidateNamesTheCode(t *testing.T) {
	knowsRecon := func(name string) bool { return name == "recon" }
	long := SubAgentDef{Role: "web", Route: strings.Repeat("é", MaxRouteChars+1)}
	if err := long.validate(knowsRecon); apperr.CodeOf(err) != apperr.RoleRouteTooLong {
		t.Fatalf("error = %v, want %v", err, apperr.RoleRouteTooLong)
	}
	err := SubAgentDef{Role: "web", Skills: []string{"recon", "ghost"}}.validate(knowsRecon)
	if apperr.CodeOf(err) != apperr.RoleSkillUnknown {
		t.Fatalf("error = %v, want %v", err, apperr.RoleSkillUnknown)
	}
	if !strings.Contains(err.Error(), "web") || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("error must name the role and the skill: %v", err)
	}
}

// assertRolesLoaded loads definition next to a sound role, which has to load
// whatever happens to the other one.
func assertRolesLoaded(t *testing.T, definition string, kept bool) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"under-test.yaml": definition, "good.yaml": "role: good\nidentity: i\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	defs, err := LoadSubAgentDefs(dir, func(name string) bool { return name == "recon" })
	if err != nil {
		t.Fatal(err)
	}
	roles := make(map[string]bool, len(defs))
	for _, d := range defs {
		roles[d.Role] = true
	}
	if !roles["good"] || roles["web"] != kept {
		t.Fatalf("loaded %v for %q, want good and web=%v", roles, definition, kept)
	}
}
