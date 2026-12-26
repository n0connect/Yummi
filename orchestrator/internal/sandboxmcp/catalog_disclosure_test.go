package sandboxmcp

import (
	"strings"
	"testing"

	"github.com/n0connect/yummi/shared/toolspec"
)

// Who approves a call reads this text, so every argument that runs has to be in it.
func TestRenderCommand_ShowsEveryArgument(t *testing.T) {
	cases := []struct {
		name, tool string
		args       map[string]any
		want       string
	}{
		{"boolean", "nikto_scan", map[string]any{"host": "http://x", "tuned": true}, "tuned=true"},
		{"false is a choice too", "nikto_scan", map[string]any{"host": "http://x", "safe": false}, "safe=false"},
		{"number", "nikto_scan", map[string]any{"host": "http://x", "threads": 500.0}, "threads=500"},
		{"number that is cut", "katana_crawl", map[string]any{"url": "http://x", "depth": 3.7}, "depth=3.7"},
		{"nested", "burp_call_tool",
			map[string]any{"tool_name": "send", "arguments": map[string]any{"port": 443.0, "tls": false}},
			`arguments={"port":443,"tls":false}`},
		{"a value that stands there for another reason", "browser_eval",
			map[string]any{"script": "document.title", "js": "title"}, `js="title"`},
		{"coordinates next to a reference", "browser_interact",
			map[string]any{"action": "click", "ref": "@e1", "x": 5.0, "y": 9.0}, "x=5"},
		{"list", "consolidate_hosts",
			map[string]any{"domain": "example.com", "input_files": []any{"a.txt", 7.0}}, "7"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RenderCommand(c.tool, c.args); !strings.Contains(got, c.want) {
				t.Errorf("RenderCommand = %q, without %q", got, c.want)
			}
		})
	}
}

// No tool of the catalog may swallow an argument its renderer does not know.
func TestRenderCommand_NoToolHidesAnUnknownArgument(t *testing.T) {
	for _, spec := range toolspec.All() {
		tool := spec.Name
		got := RenderCommand(tool, map[string]any{"zz_text": "t", "zz_number": 41.0, "zz_flag": true})
		for _, want := range []string{`zz_text="t"`, "zz_number=41", "zz_flag=true"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q hides %s", tool, got, want)
			}
		}
	}
}
