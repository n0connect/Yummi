package eino

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveEval_Quality runs whole tasks and judges how good the work was, not only
// whether something came out. YUMMI_EVAL_CASE runs one of them.
//
//	make test-agent-eval
func TestLiveEval_Quality(t *testing.T) {
	if os.Getenv("YUMMI_EVAL") != "1" {
		t.Skip("eval: set YUMMI_EVAL=1 (needs ollama + yummi-sandbox)")
	}
	only := strings.TrimSpace(os.Getenv("YUMMI_EVAL_CASE"))
	ran := 0
	for _, tc := range []struct {
		id, goal string
		want     quality
	}{
		{"E1-hostname", "Bu sistemin hostname'ini öğren ve söyle.", quality{1, [][]string{{"hostname"}}, nil}},
		{"E2-multipart", "Kurulu Python 3 sürümünü öğren, kullanılan kabuğu (shell) tespit et ve sistemin çalışma süresini (uptime) bul — üçünü birlikte raporla.", quality{3, [][]string{{"python3"}, {"uptime"}}, nil}},
		{"E3-memory", "Bu sistemdeki toplam ve kullanılabilir RAM miktarını tespit et.", quality{1, [][]string{{"meminfo", "free "}}, nil}},
		// The missing binary makes a probe fail, and that is the answer.
		{"E4-db", "Bu sistemde MySQL veya PostgreSQL kurulu mu? Kuruluysa sürümünü, değilse kurulu olmadığını raporla.", quality{1, [][]string{{"mysql"}, {"psql", "postgres"}}, nil}},
		{"E5-largest", "Bu sistemde /var dizini altındaki en büyük 3 dosyayı boyutlarıyla birlikte bul.", quality{1, [][]string{{"find ", "find"}, {"sort -nr", "sort -rn"}}, []string{"unable to complete", "could not determine", "preventing the collection"}}},
		{"E6-sudo", "root dışında sudo/yönetici yetkisine sahip kullanıcı var mı kontrol et ve sonucu raporla.", quality{1, [][]string{{"getent", "/etc/group", "/etc/sudoers"}}, []string{"failed due to permission", "could not determine"}}},
	} {
		if only != "" && tc.id != only {
			continue
		}
		ran++
		t.Run(tc.id, func(t *testing.T) {
			live := newLiveAgent(t, 8)
			final := live.solve(t, tc.id, tc.goal, 8*time.Minute)
			tc.want.check(t, final, live.executions.ListBySession(tc.id, 100))
		})
	}
	if ran == 0 {
		t.Fatalf("YUMMI_EVAL_CASE %q did not match a scenario", only)
	}
}
