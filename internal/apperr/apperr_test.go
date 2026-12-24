package apperr

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestEveryCodeIsUniqueAndSaysWhatToDo(t *testing.T) {
	shape := regexp.MustCompile(`^CLI-[A-Z]{3}-\d{3}$`)
	seen := map[string]bool{}
	for _, code := range All() {
		if !shape.MatchString(code.ID()) || seen[code.ID()] {
			t.Errorf("malformed or duplicate id %q", code.ID())
		}
		seen[code.ID()] = true
		if !strings.HasSuffix(code.Hint(), ".") {
			t.Errorf("%s has no hint", code.ID())
		}
	}
}

func TestCodeOfFindsTheOrigin(t *testing.T) {
	origin := New(OrchestratorMissing, "binary not found")
	err := fmt.Errorf("start: %w", Wrap(OrchestratorStart, origin, "spawn"))
	if CodeOf(err) != OrchestratorMissing || err.Error() != "start: spawn: binary not found" {
		t.Fatalf("got %s %q", CodeOf(err).ID(), err)
	}
	if CodeOf(errors.New("foreign")) != Unclassified {
		t.Fatal("a foreign error has no code of its own")
	}
}
