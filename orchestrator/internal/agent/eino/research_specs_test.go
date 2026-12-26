package eino

import (
	"context"
	"testing"
)

func TestResearchToolSpecsDoNotExposeProviderAuthority(t *testing.T) {
	for _, name := range []string{"web_search", "web_fetch", "browser_session"} {
		tool := newPentestTool(name, &pipeline{
			taskRef: taskRef{},
		})
		info, err := tool.Info(context.Background())
		if err != nil || info.Name != name {
			t.Fatalf("tool schema unavailable: %v", err)
		}
		params, err := info.ToJSONSchema()
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"api_key", "endpoint", "headers", "script", "cookie"} {
			if _, ok := params.Properties.Get(key); ok {
				t.Fatalf("research tool exposed provider authority: %s", key)
			}
		}
	}
}
