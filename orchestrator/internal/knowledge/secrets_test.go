package knowledge

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/database"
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

// openStoreFile opens the database in file as the service does at its start.
func openStoreFile(t *testing.T, file string) (*Store, *sql.DB) {
	t.Helper()
	db, err := database.Open(file)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	s, err := NewStore(db)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return s, db
}

func TestOpeningTheStoreKeepsQuotesThatAreData(t *testing.T) {
	const command = `curl --data-urlencode "q=' OR 1=1 --" http://<TARGET>/`
	file := filepath.Join(t.TempDir(), "old.db")
	_, db := openStoreFile(t, file)
	if _, err := db.Exec(`INSERT INTO procedural_memory(id,tool,command_pattern,outcome,hit_count,last_used_at,created_at)
		VALUES('a','curl',?,'worked',1,1,1)`, command); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	_, db = openStoreFile(t, file)
	defer func() { _ = db.Close() }()
	var pattern string
	if err := db.QueryRow(`SELECT command_pattern FROM procedural_memory WHERE id='a'`).Scan(&pattern); err != nil {
		t.Fatalf("read: %v", err)
	}
	if pattern != command {
		t.Fatalf("pattern=%q, want %q", pattern, command)
	}
}

func TestOpeningTheStoreCleansOldRows(t *testing.T) {
	file := filepath.Join(t.TempDir(), "old.db")
	s, db := openStoreFile(t, file)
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

	_, db = openStoreFile(t, file)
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

func TestNoSecretSurvivesInHardForms(t *testing.T) {
	const (
		jwt   = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJFeGFtcGxlIn0.ExampleSignature00"
		crypt = "$6$ExampleSalt$ExampleHashExampleHashExampleHash00"
		krb   = "$krb5tgs$23$*svc$CORP$http/web*$0011aabb$ccdd2233"
	)
	for command, secrets := range map[string][]string{
		// a command inside a word that is not quoted as a whole
		`bash -c mysql\ -u\ jsmith\ -pExample-Pass1`:                                  {"jsmith", "Example-Pass1"},
		`ssh root@10.0.0.5 --command='mysql -pExample-Pass1'`:                         {"Example-Pass1"},
		`bash -c "curl -H \"Authorization: Bearer Example-Token1\" http://10.0.0.5/"`: {"Example-Token1"},
		// JSON bodies
		`curl -d '{"username":"jsmith","password":"Example-Pass1"}' http://10.0.0.5/`: {"jsmith", "Example-Pass1"},
		`curl -d '{"password": "Example Pass1", "pin_key": 918273}' http://10.0.0.5/`: {"Example", "Pass1", "918273"},
		`curl -d "{\"password\":\"Example-Pass1\"}" http://10.0.0.5/`:                 {"Example-Pass1"},
		`curl -d '{\"password\":\"Example-Pass1\"}' http://10.0.0.5/`:                 {"Example-Pass1"},
		`curl -d '{"password":"Example\"Pass1"}' http://10.0.0.5/`:                    {"Example", "Pass1"},
		// options of one tool
		"redis-cli -h 10.0.0.5 -a Example-Pass1 ping": {"Example-Pass1"},
		"redis-cli -h 10.0.0.5 AUTH Example-Pass1":    {"Example-Pass1"},
		"snmpwalk -v2c -c Example-Pass1 10.0.0.5":     {"Example-Pass1"},
		"snmpbulkwalk -v2c -cExample-Pass1 10.0.0.5":  {"Example-Pass1"},
		"onesixtyone 10.0.0.5 Example-Pass1":          {"Example-Pass1"},
		// plain arguments and input
		"echo 'Example-Pass1' | sudo -S id":                         {"Example-Pass1"},
		"echo Example-Pass1 | su - root -c id":                      {"Example-Pass1"},
		`printf 'Example-Pass1\nExample-Pass1\n' | sudo passwd bob`: {"Example-Pass1"},
		"echo 'bob:Example-Pass1' | chpasswd":                       {"Example-Pass1"},
		"net user bob Example-Pass1 /add":                           {"Example-Pass1"},
		`cmd /c "net user bob Example-Pass1 /add"`:                  {"Example-Pass1"},
		"sudo -S id <<< Example-Pass1":                              {"Example-Pass1"},
		"sudo -S id <<<'Example Pass1'":                             {"Example", "Pass1"},
		// token shapes
		"./replay.sh " + jwt:         {jwt},
		"./crack.sh '" + crypt + "'": {"ExampleHash"},
		"./crack.sh '" + krb + "'":   {"0011aabb", "ccdd2233"},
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

func TestHardFormsKeepTheTechnique(t *testing.T) {
	for command, want := range map[string]string{
		`curl -d '{"username":"jsmith","remember":true}' http://10.0.0.5/`: `curl -d '{"username":"<SECRET>","remember":true}' http://<TARGET>/`,
		"echo 'Example-Pass1' | sudo -S id":                                "echo <SECRET> | sudo -S id",
		"echo -n id | base64":                                              "echo -n id | base64",
		"snmpwalk -v2c -c Example-Pass1 10.0.0.5":                          "snmpwalk -v2c -c <SECRET> <TARGET>",
		"net user bob /domain":                                             "net user bob /domain",
		"cat users | grep passwd":                                          "cat users | grep passwd",
		`printf "a\tb" | wc -c`:                                            `printf "a\tb" | wc -c`,
		`curl --data-urlencode "q=' OR 1=1 --" http://10.0.0.5/`:           `curl --data-urlencode "q=' OR 1=1 --" http://<TARGET>/`,
	} {
		_, got, _ := strings.Cut(recordedPattern(t, command), " | ")
		if got != want {
			t.Errorf("%q = %q, want %q", command, got, want)
		}
	}
}

func TestUnreliableFormsAreDropped(t *testing.T) {
	for _, command := range []string{
		`bash -c "mysql -p'Example-Pass1"`,
		`bash -c "xfreerdp /p:'Example-Pass1"`,
		`bash -c "curl http://bob:'Example-Pass1'@10.0.0.5/ # don't"`,
		`curl --data-urlencode "q=' OR 1=1 --password Example-Pass1" http://10.0.0.5/`,
		`curl -d '{"credentials":["jsmith","Example-Pass1"]}' http://10.0.0.5/`,
		`curl -d '{"password":"Example-Pass1' http://10.0.0.5/`,
		"(echo Example-Pass1; echo Example-Pass1) | passwd bob",
		"chpasswd <<EOF\nbob:Example-Pass1\nEOF",
		"cat <<EOF | chpasswd\nbob:Example-Pass1\nEOF",
		"cat<<EOF | chpasswd\nbob:Example-Pass1\nEOF",
		"echo x | chpasswd 0<<EOF\nbob:Example-Pass1\nEOF",
		"{ echo Example-Pass1; echo Example-Pass1; } | passwd bob",
		"for u in bob; do echo $u:Example-Pass1; done | chpasswd",
		"echo Example-Pass1 | (sleep 1; passwd bob)",
		"sh -c 'echo Example-Pass1' | passwd bob",
		"cat <(echo Example-Pass1) | passwd bob",
		"cat pass.txt | sudo -S id",
		"(echo Example-Pass1; echo Example-Pass1)2>/dev/null | passwd bob",
		"passwd bob < <(echo Example-Pass1)",
		"cat > /tmp/f <<EOF\nbob:Example-Pass1\nEOF\nchpasswd < /tmp/f",
	} {
		if kept, ok := scrubTarget(command); ok {
			t.Errorf("%q was kept: %s", command, kept)
		}
	}
}
