package skill

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

func TestReadSkillLoadsASkillDirectory(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "probe", `---
name: probe
description: bounded service probe
metadata:
  version: 2.1.0
  triggers: probe, banner grab
---
Read the banner first.

## Sources

- https://example.test/probe
`)
	s, err := ReadSkill(filepath.Join(dir, "probe"), "builtin")
	if err != nil {
		t.Fatalf("ReadSkill: %v", err)
	}
	if s.Version != "2.1.0" || !reflect.DeepEqual(s.Triggers, []string{"probe", "banner grab"}) {
		t.Fatalf("metadata not read: %+v", s)
	}
	if s.Knowledge != "Read the banner first.\n" || !reflect.DeepEqual(s.References, []string{"https://example.test/probe"}) {
		t.Fatalf("body not split into knowledge and sources: %q %v", s.Knowledge, s.References)
	}
}

func TestReadSkillRefusesAWrongNameWithItsCode(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "folder", "---\nname: other\nmetadata:\n  triggers: x\n---\nk\n")
	_, err := ReadSkill(filepath.Join(dir, "folder"), "builtin")
	if apperr.CodeOf(err) != apperr.SkillInvalid {
		t.Fatalf("want %s, got %v", apperr.SkillInvalid.ID(), err)
	}
}

func TestEncodeDecodeKeepsCommasAndSourcesLikeText(t *testing.T) {
	in := Skill{
		Name: "odd", Description: "has: a colon", Version: "1.0.0",
		Triggers: []string{"a, b", "c"}, Knowledge: "## Sources\n\nprose, not a list",
		Provenance: Provenance{Origin: "auto", Source: "task:1"},
	}
	body, err := Encode(in)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	out, err := Decode(body)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip changed the skill:\n in %#v\nout %#v", in, out)
	}
}

// An approved skill written by an earlier release must still load after an
// update, and the user's file must survive the conversion.
func TestMigrateLegacyDirKeepsAnApprovedSkill(t *testing.T) {
	dir := t.TempDir()
	old := "name: recon-sweep\ndescription: fast port sweep\ntriggers:\n  - sweep\ntools:\n  - masscan\nknowledge: run masscan first\nplan_step_limit: 1\nschema_version: 1\n"
	path := filepath.Join(dir, "recon-sweep.yaml")
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	MigrateLegacyDir(dir)
	MigrateLegacyDir(dir) // a second start changes nothing

	reg, err := LoadDirWithOrigin(dir, "auto")
	if err != nil {
		t.Fatalf("LoadDirWithOrigin: %v", err)
	}
	s, ok := reg.Lookup("recon-sweep")
	if !ok || s.Knowledge != "run masscan first" || s.Provenance.Origin != "auto" || !reflect.DeepEqual(s.Tools, []string{"masscan"}) {
		t.Fatalf("converted skill wrong: ok=%v %+v", ok, s)
	}
	kept, err := os.ReadFile(path + migratedExt)
	if err != nil || string(kept) != old {
		t.Fatalf("the earlier file must be kept unchanged: %v", err)
	}
}
