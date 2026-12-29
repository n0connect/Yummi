package eino

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/n0connect/yummi/orchestrator/internal/scope"
)

// The loop guard refuses commands that cannot teach the model anything new: the
// same command again, the same few in a circle, one tool with trivially different
// flags, or one route tried over and over. Without it a weak model spends its whole
// step budget on repetition.

const (
	loopWindowSize        = 6
	loopRepeatLimit       = 3
	loopToolThrashAt      = 4
	loopZeroProgressLimit = 4
)

type resultStreak struct {
	resHash string
	count   int
}

// loopGuard remembers the recent commands and output hashes of one run.
// It needs no lock, because the tools of a run are called one after another
// (ExecuteSequentially).
type loopGuard struct {
	hashes         []string                // commandHash fingerprints, most recent last
	cmds           []string                // raw commands, same order, for thrash/display
	families       []string                // hypothesis-family keys (host + route), most recent last
	lastResultHash map[string]string       // commandHash -> sha256 prefix of its most recent output
	sameResultRun  map[string]int          // commandHash -> consecutive identical-result repeats
	hostToolStreak map[string]resultStreak // "tool|host" -> consecutive identical output streak
	lastCmdHash    string                  // hash of the immediately preceding command
}

// isStatefulInteractiveTool returns true for tools that legitimately run
// repeatedly in normal workflows (e.g. re-snapshotting after a click, reading a
// live tmux session, sending successive commands inside a persistent shell, or
// clicking/filling different elements in a browser).
func isStatefulInteractiveTool(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	tok := strings.ToLower(fields[0])
	if idx := strings.IndexAny(tok, "[("); idx > 0 {
		tok = tok[:idx]
	}
	switch tok {
	case "browser_snapshot", "browser_interact", "browser_logs", "browser_tabs",
		"browser_storage", "browser_eval", "browser_open", "browser_screenshot",
		"term_run", "term_read", "term_wait", "term_keys", "term_list", "term_open", "term_close",
		"read_output":
		return true
	default:
		return false
	}
}

// recordResult records the output of command so the guard knows whether a
// repeated stateful call or tweaked tool invocation against the same host
// actually observed new state or made zero progress.
func (g *loopGuard) recordResult(command, output string) {
	if g == nil {
		return
	}
	if g.lastResultHash == nil {
		g.lastResultHash = make(map[string]string)
		g.sameResultRun = make(map[string]int)
		g.hostToolStreak = make(map[string]resultStreak)
	}
	h := loopCommandHash(command)
	resHash := loopCommandHash(output)
	if prev, ok := g.lastResultHash[h]; ok && prev == resHash {
		g.sameResultRun[h]++
	} else {
		g.sameResultRun[h] = 0
	}
	g.lastResultHash[h] = resHash

	if !isStatefulInteractiveTool(command) {
		if key := loopHostToolKey(command); key != "" {
			st := g.hostToolStreak[key]
			if st.resHash == resHash {
				st.count++
			} else {
				st = resultStreak{resHash: resHash, count: 1}
			}
			g.hostToolStreak[key] = st
		}
	}
}

func loopHostToolKey(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return ""
	}
	host := scope.ExtractTarget(cmd)
	if host == "" {
		return ""
	}
	return strings.ToLower(fields[0]) + "|" + strings.ToLower(host)
}

func (g *loopGuard) checkZeroProgress(command string) string {
	key := loopHostToolKey(command)
	if key == "" || g.hostToolStreak == nil {
		return ""
	}
	st := g.hostToolStreak[key]
	if st.count < loopZeroProgressLimit {
		return ""
	}
	delete(g.hostToolStreak, key)
	parts := strings.SplitN(key, "|", 2)
	return "Your last " + strconv.Itoa(loopZeroProgressLimit) + " `" + parts[0] + "` calls against " + parts[1] +
		" returned the exact same output with zero progress. Stop tweaking the same request — inspect the response headers/errors, " +
		"switch to a fundamentally different technique or tool, load a relevant skill via `skill_view`, or delegate via `handoff`."
}

// check records command and returns a non-empty block reason if the task
// looks stuck. Stateful/interactive tools (browser_snapshot, term_read,
// term_run, etc.) are permitted to re-run whenever another command ran in
// between or when their output actually changed, blocking only when the same
// call produces zero new state.
func (g *loopGuard) check(command string) string {
	hash := loopCommandHash(command)
	if isStatefulInteractiveTool(command) {
		prevCmd := g.lastCmdHash
		g.lastCmdHash = hash
		if prevCmd == hash && g.sameResultRun != nil && g.sameResultRun[hash] >= 1 {
			return "You ran `" + command + "` repeatedly and got the exact same output with no state change. " +
				"Interact with the session/page first, try a DIFFERENT approach, or call finish."
		}
		if fam := loopFamily(command); fam != "" {
			g.families = loopPushWindow(g.families, fam, loopWindowSize)
			if loopWindowCount(g.families, fam) >= loopFamilyLimit {
				g.families = nil
				return "You have made " + strconv.Itoa(loopFamilyLimit) + " attempts at the same route (" + fam + ") " +
					"without changing the underlying assumption. Name the assumption that the failed attempts " +
					"share, and test a DIFFERENT one (another route, another parameter, another technique), or " +
					"update the plan / finish."
			}
		}
		return ""
	}
	g.lastCmdHash = hash
	g.hashes = loopPushWindow(g.hashes, hash, loopWindowSize)
	g.cmds = loopPushWindow(g.cmds, command, loopWindowSize)

	if loopIsStuck(g.hashes) {
		msg := "You are repeating the same commands. Recent: [" + strings.Join(g.cmds, ", ") +
			"]. STOP repeating — choose a DIFFERENT command, update the plan, or finish if the goal is already met."
		// Start over from this command, or every later turn would be blocked too.
		g.hashes = []string{hash}
		g.cmds = []string{command}
		return msg
	}
	if loopWindowCount(g.hashes, hash) >= 2 {
		return "You already ran this exact command recently: `" + command + "`\n" +
			"Re-running it produces the same output you already have. Choose a DIFFERENT command, " +
			"update the plan, or finish if the goal is met."
	}
	if tool, thrashing := loopToolThrash(g.cmds); thrashing {
		g.hashes = nil
		g.cmds = nil
		return "You have run `" + tool + "` several times with only trivially-different flags. These produce the SAME class of " +
			"information you already have — you are not learning anything new. STOP re-querying with `" + tool +
			"`: analyze the output you already collected, switch to a DIFFERENT tool/approach, update the plan, or finish if the goal is met."
	}
	if msg := g.checkZeroProgress(command); msg != "" {
		return msg
	}
	// Hypothesis-level repetition: different tools and encodings can still be
	// one idea retried (e.g. printf/curl/for-loops all probing /cgi-bin/ on the
	// same host). Counted per host+route; only URL-form commands are counted.
	if fam := loopFamily(command); fam != "" {
		g.families = loopPushWindow(g.families, fam, loopWindowSize)
		if loopWindowCount(g.families, fam) >= loopFamilyLimit {
			g.families = nil
			return "You have made " + strconv.Itoa(loopFamilyLimit) + " attempts at the same route (" + fam + ") " +
				"without changing the underlying assumption. Name the assumption that the failed attempts " +
				"share, and test a DIFFERENT one (another route, another parameter, another technique), or " +
				"update the plan / finish."
		}
	}
	return ""
}

// loopFamilyLimit is how many URL-route attempts against one host+route are
// allowed in the window before the guard forces a change of hypothesis.
const loopFamilyLimit = 5

var loopHTTPMethod = regexp.MustCompile(`(get|post|put|head) /`)

// loopFamily returns a host+first-route-segment key for URL-form commands, or
// "" if the command has no URL path (nmap-style host scans are not counted).
// Encoded traversal sequences are decoded first so `.%2e/`, `%%2e`, and `..`
// variants of the same route map to the same key.
func loopFamily(cmd string) string {
	host := scope.ExtractTarget(cmd)
	if host == "" {
		return ""
	}
	low := strings.ToLower(cmd)
	low = strings.ReplaceAll(low, "%%", "%")
	low = strings.ReplaceAll(low, "%2e", ".")
	// Raw HTTP (printf/nc) carries the route after the method, not after the host.
	var rest string
	if m := loopHTTPMethod.FindStringIndex(low); m != nil {
		rest = low[m[1]-1:] // keep the leading "/"
	} else if idx := strings.Index(low, host); idx >= 0 {
		rest = low[idx+len(host):]
	}
	if !strings.HasPrefix(rest, "/") {
		return ""
	}
	seg := strings.TrimLeft(rest, "/")
	if end := strings.IndexAny(seg, "/ \"'\r\n\t"); end >= 0 {
		seg = seg[:end]
	}
	// A traversal's first segment is "." or ".." — the real route is after it.
	if seg == "" || strings.Trim(seg, ".") == "" {
		rest2 := strings.TrimLeft(rest, "/.")
		seg = rest2
		if end := strings.IndexAny(seg, "/ \"'\r\n\t"); end >= 0 {
			seg = seg[:end]
		}
	}
	if seg == "" {
		return ""
	}
	return host + "|" + seg
}

func loopCommandHash(cmd string) string {
	normalized := strings.Join(strings.Fields(cmd), " ")
	sum := sha256.Sum256([]byte(normalized))
	return fmt.Sprintf("%x", sum[:4])
}

func loopPushWindow(window []string, value string, cap int) []string {
	window = append(window, value)
	if len(window) > cap {
		window = window[len(window)-cap:]
	}
	return window
}

func loopWindowCount(window []string, value string) int {
	n := 0
	for _, v := range window {
		if v == value {
			n++
		}
	}
	return n
}

// loopIsStuck checks for >= loopRepeatLimit exact repeats or an A->B->A->B cycle.
func loopIsStuck(window []string) bool {
	if len(window) < loopRepeatLimit {
		return false
	}
	counts := make(map[string]int, len(window))
	for _, h := range window {
		counts[h]++
		if counts[h] >= loopRepeatLimit {
			return true
		}
	}
	if len(window) >= 4 {
		last := window[len(window)-4:]
		if last[0] == last[2] && last[1] == last[3] && last[0] != last[1] {
			return true
		}
	}
	return false
}

// loopToolThrash reports the tool name a window is thrashing on: the same
// first token appearing >= loopToolThrashAt times WITHOUT changing its target,
// URL, or non-flag operand (catches "ps -ef" / "ps -ejH" / "ps aux" / "ps -el"
// rotation while permitting 4 distinct curl_probe pages or 4 distinct file reads).
func loopToolThrash(commands []string) (string, bool) {
	type toolStat struct {
		count    int
		operands map[string]struct{}
	}
	stats := make(map[string]*toolStat, len(commands))
	for _, c := range commands {
		fields := strings.Fields(c)
		if len(fields) == 0 {
			continue
		}
		tool := fields[0]
		st := stats[tool]
		if st == nil {
			st = &toolStat{operands: make(map[string]struct{})}
			stats[tool] = st
		}
		st.count++
		if op := nonFlagOperandSignature(fields[1:]); op != "" {
			st.operands[op] = struct{}{}
		}
		if st.count >= loopToolThrashAt && len(st.operands) <= 1 {
			return tool, true
		}
	}
	return "", false
}

func nonFlagOperandSignature(args []string) string {
	var ops []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		ops = append(ops, a)
	}
	return strings.Join(ops, " ")
}
