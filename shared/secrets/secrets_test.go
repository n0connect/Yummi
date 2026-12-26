package secrets

import (
	"encoding/json"
	"os"
	"testing"
)

func TestShapes(t *testing.T) {
	raw, err := os.ReadFile("testdata/samples.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples struct{ Hidden, Shown []string }
	if err := json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	if len(samples.Hidden) == 0 || len(samples.Shown) == 0 {
		t.Fatal("no samples")
	}
	for _, secret := range samples.Hidden {
		if got := Shapes.ReplaceAllString("a "+secret+" b", "X"); got != "a X b" {
			t.Errorf("%q leaves %q", secret, got)
		}
	}
	for _, text := range samples.Shown {
		if Shapes.MatchString(text) {
			t.Errorf("%q passes for a credential", text)
		}
	}
}
