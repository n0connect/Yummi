package knowledge

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// recordedPattern records command in a real database and returns what was kept.
func recordedPattern(t *testing.T, command string) string {
	t.Helper()
	s, _ := fileStore(t)
	if err := s.RecordTactic(context.Background(), command, OutcomeWorked, nil, ""); err != nil {
		t.Fatalf("RecordTactic: %v", err)
	}
	tactics := s.ListAllTactics(10)
	if len(tactics) != 1 {
		t.Fatalf("%q: want one tactic, got %+v", command, tactics)
	}
	return tactics[0].Tool + " | " + tactics[0].CommandPattern
}

func TestNoSecretSurvivesScrubbing(t *testing.T) {
	const hash = "aad3b435b51404eeaad3b435b51404ee"
	for command, secrets := range map[string][]string{
		"netexec smb 10.0.0.5 -u jsmith -p 'Pass1 word'":                   {"jsmith", "Pass1", "word"},
		"nxc smb 10.0.0.5 -u jsmith kdoe -p Winter2026 Summer2026":         {"jsmith", "kdoe", "Winter2026", "Summer2026"},
		"impacket-secretsdump corp.local/jsmith:Pass1@10.0.0.5":            {"jsmith", "Pass1"},
		"secretsdump.py -hashes :" + hash + " corp/jsmith@10.0.0.5":        {"jsmith", hash},
		"GetNPUsers.py corp.local/jsmith:Pass1 -dc-ip 10.0.0.5":            {"jsmith", "Pass1"},
		"smbclient //10.0.0.5/share -U 'jsmith%Pass1'":                     {"jsmith", "Pass1"},
		"curl -H 'Authorization: Basic anNtaXRo' http://10.0.0.5/":         {"anNtaXRo"},
		`curl -H "Cookie: sid=abc123; x=def456" http://10.0.0.5/`:          {"abc123", "def456"},
		"curl -H 'X-Api-Key: k3yk3y' http://10.0.0.5/":                     {"k3yk3y"},
		"curl -sku jsmith:Pass1 http://10.0.0.5/":                          {"jsmith", "Pass1"},
		"curl http://jsmith:Pass1@10.0.0.5/admin":                          {"jsmith", "Pass1"},
		"curl -d 'username=jsmith&password=Pass 1x' http://10.0.0.5/login": {"jsmith", "Pass 1x", "1x"},
		"mysql -h 10.0.0.5 -u jsmith -pS3cret99":                           {"jsmith", "S3cret99"},
		"hydra -l jsmith -p Pass1 ssh://10.0.0.5":                          {"jsmith", "Pass1"},
		"evil-winrm -i 10.0.0.5 -u jsmith -H " + hash:                      {"jsmith", hash},
		"export TOKEN='abc 123'":                                           {"abc", "123"},
		"API_KEY=abc123 ./check.sh 10.0.0.5":                               {"abc123"},
		"bash -c 'mysql -u jsmith -pS3cret99'":                             {"jsmith", "S3cret99"},
		"sshpass -p Pass1 ssh -p 2222 root@10.0.0.5":                       {"Pass1"},
		"wpscan --url http://10.0.0.5 --api-token=abc123 --password Pass1": {"abc123", "Pass1"},
		"xfreerdp /v:10.0.0.5 /u:jsmith /p:Pass1":                          {"jsmith", "Pass1"},
		"mysql -h 10.0.0.5 -pPassword123":                                  {"Password123"},
	} {
		kept := recordedPattern(t, command)
		for _, secret := range secrets {
			if strings.Contains(kept, secret) {
				t.Errorf("%q kept %q: %s", command, secret, kept)
			}
		}
		if !strings.Contains(kept, secretPlaceholder) {
			t.Errorf("%q has no placeholder: %s", command, kept)
		}
		_, pattern, _ := strings.Cut(kept, " | ")
		if again, ok := scrubTarget(pattern); !ok || again != pattern {
			t.Errorf("scrubbing %q again gave %q", pattern, again)
		}
	}
}

func TestScrubbingKeepsTheTechnique(t *testing.T) {
	for command, want := range map[string]string{
		"nmap -p- -sV 10.0.0.5":                            "nmap -p- -sV <TARGET>",
		"sudo nmap -p 80,443 10.0.0.5":                     "sudo nmap -p 80,443 <TARGET>",
		"ssh -p 2222 root@10.0.0.5 id":                     "ssh -p 2222 root@<TARGET> id",
		"ffuf -u http://10.0.0.5/FUZZ -w words -mc 200":    "ffuf -u http://<TARGET>/FUZZ -w words -mc 200",
		"curl -sI -H 'Accept: text/html' http://10.0.0.5/": "curl -sI -H 'Accept: text/html' http://<TARGET>/",
		"find / -perm -4000 -type f 2>/dev/null":           "find / -perm -4000 -type f 2>/dev/null",
		"netexec smb 10.0.0.5 -u jsmith -p Pass1 --shares": "netexec smb <TARGET> -u <SECRET> -p <SECRET> --shares",
	} {
		_, got, _ := strings.Cut(recordedPattern(t, command), " | ")
		if got != want {
			t.Errorf("%q = %q, want %q", command, got, want)
		}
	}
}

// The current task's own command still matches its stored shape.
func TestScrubbedSecretsStillExclude(t *testing.T) {
	s, _ := fileStore(t)
	ctx := context.Background()
	if err := s.RecordTactic(ctx, "netexec smb 10.0.0.5 -u jsmith -p Pass1", OutcomeWorked, nil, ""); err != nil {
		t.Fatalf("RecordTactic: %v", err)
	}
	items, err := NewStructuredRetrieval(s).Retrieve(ctx, Query{
		Tools: []string{"netexec"}, ExcludeCommands: []string{"netexec smb 10.0.0.9 -u kdoe -p Other2"},
	})
	if err != nil || len(items) != 0 {
		t.Fatalf("want nothing, got %+v, %v", items, err)
	}
}

func TestOpeningTheStoreCleansOldRows(t *testing.T) {
	file := filepath.Join(t.TempDir(), "old.db")
	open := func() (*Store, *sql.DB) {
		db, err := sql.Open("sqlite3", file)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		s, err := NewStore(db)
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		return s, db
	}
	s, db := open()
	for id, command := range map[string]string{
		"a": "netexec smb <TARGET> -u jsmith -p Pass1",
		"b": "netexec smb <TARGET> -u kdoe -p Other2",
	} {
		if _, err := db.Exec(`INSERT INTO procedural_memory(id,tool,command_pattern,outcome,hit_count,last_used_at,created_at)
			VALUES(?,'netexec',?,'worked',2,1,1)`, id, command); err != nil {
			t.Fatalf("insert: %v", err)
		}
		saveVector(t, s, "procedural_memory", id, "m", []float32{1})
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	_, db = open()
	defer func() { _ = db.Close() }()
	var rows, hits, vectors int
	var pattern string
	if err := db.QueryRow(`SELECT COUNT(*), SUM(hit_count), MIN(command_pattern) FROM procedural_memory`).Scan(&rows, &hits, &pattern); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM embeddings`).Scan(&vectors); err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	if rows != 1 || hits != 4 || vectors != 0 || pattern != "netexec smb <TARGET> -u <SECRET> -p <SECRET>" {
		t.Fatalf("rows=%d hits=%d vectors=%d pattern=%q", rows, hits, vectors, pattern)
	}
}
