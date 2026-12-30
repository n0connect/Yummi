package knowledge

import (
	"context"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/database/databasetest"
)

func memStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(databasetest.New(t)) // in-memory map path
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s
}

func TestRecordAndListFinding(t *testing.T) {
	s := memStore(t)
	ctx := context.Background()
	f := Finding{
		SessionID: "sess1", TaskID: "task1", Severity: "high",
		Title: "open redis", Description: "no auth", Evidence: "PING/PONG",
		Source: "agent",
	}
	if err := s.RecordFinding(ctx, f); err != nil {
		t.Fatalf("RecordFinding: %v", err)
	}
	got := s.ListFindings("sess1")
	if len(got) != 1 {
		t.Fatalf("want 1 finding, got %d", len(got))
	}
	if got[0].Source != "agent" || got[0].Title != "open redis" {
		t.Fatalf("unexpected finding: %+v", got[0])
	}
	if got[0].ID == "" {
		t.Fatal("finding ID not assigned")
	}
}

func TestRecordFindingDefaultsSourceManual(t *testing.T) {
	s := memStore(t)
	_ = s.RecordFinding(context.Background(), Finding{SessionID: "s", Severity: "low", Title: "x"})
	got := s.ListFindings("s")
	if len(got) != 1 || got[0].Source != "manual" {
		t.Fatalf("want source defaulted to manual, got %+v", got)
	}
}

func TestCreateAndListTarget(t *testing.T) {
	s := memStore(t)
	if err := s.CreateTarget(context.Background(), Target{SessionID: "s", Value: "10.0.0.5", InScope: true}); err != nil {
		t.Fatalf("CreateTarget: %v", err)
	}
	got := s.ListTargets("s")
	if len(got) != 1 || got[0].Value != "10.0.0.5" || !got[0].InScope {
		t.Fatalf("unexpected targets: %+v", got)
	}
}

func record(t *testing.T, s *Store, findings ...Finding) {
	t.Helper()
	for _, f := range findings {
		if err := s.RecordFinding(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindingsOnTwoHostsStayApart(t *testing.T) {
	s := memStore(t)
	record(t, s,
		Finding{SessionID: "s", Severity: "high", Title: "Default credentials", Target: "10.0.0.5", Evidence: "admin/admin", Source: "agent"},
		Finding{SessionID: "s", Severity: "high", Title: "Default credentials", Target: "10.0.0.9", Evidence: "root/root", Source: "agent"},
		Finding{SessionID: "s", Severity: "high", Title: "default credentials ", Target: "10.0.0.5", Evidence: "admin/admin again", Source: "agent"},
	)
	if got := s.ListFindings("s"); len(got) != 2 {
		t.Fatalf("two hosts and one repetition gave %d findings: %+v", len(got), got)
	}
}

func TestOperatorFindingsAreNeverMergedOrRewritten(t *testing.T) {
	s := memStore(t)
	operator := Finding{SessionID: "s", Severity: "critical", Title: "Exposed database", Evidence: "seen by the operator"}
	record(t, s, operator, operator,
		Finding{SessionID: "s", Severity: "info", Title: "Exposed database", Evidence: "nothing", Source: "agent", Verdict: "verified"})
	manual := 0
	for _, f := range s.ListFindings("s") {
		if f.Source != "manual" {
			continue
		}
		manual++
		if f.Severity != "critical" || f.Evidence != operator.Evidence || f.Verdict != "manual" {
			t.Errorf("the operator's finding was changed: %+v", f)
		}
	}
	if manual != 2 {
		t.Fatalf("the operator entered 2 findings, %d are stored", manual)
	}
}

func TestRepeatedClaimKeepsTheBetterProof(t *testing.T) {
	claim := func(severity, evidence, verdict string) Finding {
		return Finding{SessionID: "s", Severity: severity, Title: "RCE", Target: "10.0.0.5", Evidence: evidence, Source: "agent", Verdict: verdict}
	}
	proven := claim("critical", "uid=0(root)", "verified")
	guess := claim("info", "I think this is probably not exploitable at all", "candidate")
	tests := []struct {
		name   string
		claims []Finding
		want   Finding
	}{
		{"an unproven claim leaves a proven one alone", []Finding{proven, guess}, proven},
		{"a proven claim replaces an unproven one", []Finding{guess, proven}, proven},
		{"the newer of two proven claims stands", []Finding{proven, claim("high", "uid=33(www-data)", "verified")}, claim("high", "uid=33(www-data)", "verified")},
		{"a claim without evidence replaces none with it", []Finding{guess, claim("high", "", "candidate")}, guess},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := memStore(t)
			record(t, s, tt.claims...)
			got := s.ListFindings("s")
			if len(got) != 1 {
				t.Fatalf("one repeated claim gave %d findings", len(got))
			}
			if got[0].Severity != tt.want.Severity || got[0].Evidence != tt.want.Evidence || got[0].Verdict != tt.want.Verdict {
				t.Errorf("stored %s/%s %q, want %s/%s %q", got[0].Severity, got[0].Verdict, got[0].Evidence,
					tt.want.Severity, tt.want.Verdict, tt.want.Evidence)
			}
		})
	}
}
