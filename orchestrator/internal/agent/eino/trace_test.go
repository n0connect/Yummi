package eino

import (
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
)

func TestRunTrace_RecordAndSnapshot(t *testing.T) {
	tr := &runTrace{}
	tr.record("nmap -sV 10.0.0.5", "Nmap done: 1 host up", evidenceProven)
	tr.record("nmap -p- 10.0.0.6", "Nmap done: 2 hosts up", evidenceProven)
	tr.record("gobuster dir -u http://x -w common.txt", "found /admin", evidenceProven)

	tr.record("curl http://x", "TOOL_FAILED", evidenceFailed)
	tr.record("rm -rf /", "COMMAND_BLOCKED", evidenceNone)
	calls := tr.all()
	if len(calls) != 5 || knowledge.CommandTool(calls[0].Command) != "nmap" || knowledge.CommandTool(calls[2].Command) != "gobuster" {
		t.Fatalf("calls = %+v", calls)
	}
	// What never ran is no evidence, and what failed says so.
	if e := tr.evidence(); len(e) != 4 || e[2].Failed || !e[3].Failed {
		t.Fatalf("evidence = %+v", e)
	}
}

func TestRunTrace_NilSafe(t *testing.T) {
	var tr *runTrace
	tr.record("nmap 10.0.0.5", "out", evidenceProven) // must not panic
	if tr.all() != nil || tr.evidence() != nil {
		t.Fatal("a nil trace must be empty")
	}
}

func TestFinishCapture_SetAndGet(t *testing.T) {
	fc := &capture[report]{}
	if _, called := fc.get(); called {
		t.Fatal("fresh capture should report not called")
	}
	fc.set(report{Summary: "done: found nothing", Findings: looseFindings{{Title: "port 22 open"}}})
	rep, called := fc.get()
	if !called || rep.Summary != "done: found nothing" || len(rep.Findings) != 1 || rep.Findings[0].Title != "port 22 open" {
		t.Fatalf("unexpected capture state: %+v called=%v", rep, called)
	}
	fc.reset()
	if _, called := fc.get(); called {
		t.Fatal("a reset capture should report not called")
	}
}

func TestAskCapture_SetAndGet(t *testing.T) {
	ac := &capture[string]{}
	if _, called := ac.get(); called {
		t.Fatal("fresh capture should report not called")
	}
	ac.set("which credentials should I try?")
	question, called := ac.get()
	if !called || question != "which credentials should I try?" {
		t.Fatalf("unexpected capture state: question=%q called=%v", question, called)
	}
}
