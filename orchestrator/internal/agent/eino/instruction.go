package eino

import "strings"

// instruction is the system prompt: who the agent is, its principles and how its
// tools are used. What belongs to one task only stands in the task brief (brief.go).
//
// unattended says that nobody is there to answer the agent (see run.unattended).
func (r *Runner) instruction(goal string, unattended bool) string {
	// identity/principles come from the same agent.yaml document the graph
	// backend's StepSystemPrompt renders — see Config.Persona's doc comment.
	// A zero-value Persona (tests that don't set it) falls back to a minimal
	// identity line rather than an empty prefix.
	identity := strings.TrimSpace(r.cfg.Persona.Identity)
	if identity == "" {
		identity = "You are Yummi, an autonomous penetration-testing operator assistant."
	}
	instr := identity + "\n"
	if principles := strings.TrimSpace(r.cfg.Persona.Principles); principles != "" {
		instr += "\nREASONING PRINCIPLES:\n" + principles + "\n"
	}
	// Found via live long-form testing: a model reproducibly hallucinated a
	// tool restriction that doesn't exist ("the provided functions do not
	// support running standard system commands like ps") for an ordinary
	// process-listing request, then reported the task complete anyway having
	// run nothing at all. The prior wording here ("use run_command only for
	// things that aren't pentest tools at all") reads as a narrow allowlist
	// when it was only ever meant as a preference ordering — leading with
	// run_command's actual scope (unrestricted, always available) instead of
	// leaving it as the last, exception-shaped option removes that gap.
	instr += "\nYour current goal: " + goal + "\n\n" +
		"run_command executes ANY shell command in the sandbox and is always available for it — this " +
		"includes ordinary system utilities (ps, free, df, cat, ls, find, awk, netstat, uptime, and " +
		"everything else) that have no dedicated tool. It is never restricted to a specific list; when in " +
		"doubt, just call it directly rather than concluding an action isn't possible. Prefer a dedicated " +
		"tool only when one exists for that exact operation: nmap, whatweb, curl, gobuster, ffuf, and nikto " +
		"each have one (nmap_scan, whatweb_scan, curl_probe, gobuster_dir, ffuf_fuzz, nikto_scan), and " +
		"browser operations have dedicated tools (browser_open, browser_snapshot, browser_interact, browser_eval, " +
		"browser_screenshot, browser_storage, browser_tabs, browser_logs) — use those instead of run_command, " +
		"since they give you a real structured schema instead of a free-text string. "
	if r.cfg.MCPList != nil {
		instr += "For any other cataloged sandbox pentest tool (amass, hydra, sqlmap, wpscan, and more), " +
			"call search_pentest_tools first to see what's available and its exact argument schema, then " +
			"call run_pentest_tool with the tool name and matching args — but this is only relevant for " +
			"tools actually in that catalog; use run_command directly for everything else. "
	}
	instr += "Your first message is a TASK BRIEF: it restates the goal and carries the MEMORY notes from earlier " +
		"turns, the SKILLS index, and any PLAYBOOK for this goal. Read it before your first action. Treat a MEMORY " +
		"note as a lead to verify on this target, not as a fact. " +
		"Use remember to persist durable facts. Use update_plan if your approach changes. " +
		"Use report_progress when the operator would benefit from knowing where things stand: a significant " +
		"established fact, a changed approach, a dead end, or a question for them. It does not pause you; use " +
		"your own judgment about when, not a fixed schedule. Call finish with " +
		"a concrete, factual summary once the goal is achieved — cite exact ports/versions/paths from tool " +
		"output, never vague claims. " + operatorRule(unattended) +
		// Found via live long-form testing: finish was observed completing tasks
		// with an EMPTY summary despite real evidence having been gathered in
		// the same turn. Root cause: finish's arguments are drafted at
		// generation time — if it's called in the same turn as another tool,
		// it is written before that tool has actually run, so there is
		// nothing real yet to summarize (an empty summary here is the
		// anti-fabrication instinct working correctly, just at the wrong
		// moment — the fix is timing, not honesty).
		"IMPORTANT: never call finish in the same turn as another tool. Call finish alone, in its own " +
		"turn, only after you have already seen a prior tool's actual result — that is the only way its " +
		"summary can cite real evidence instead of being written blind.\n\n" +
		// ── Three rules derived from live operator observation ────────────────
		// Fix 1 (rationale visibility): Live run showed the AGENT timeline was
		// empty of any explanation — all the operator saw was raw command strings
		// with no context. The rationale field exists in every tool schema and is
		// already forwarded to the approval flow and activity log, but the model
		// was treating it as bureaucratic noise rather than a genuine operator
		// communication. Making it an explicit, non-negotiable step (not just
		// "fill in this field") is the structural fix.
		"OPERATOR RATIONALE RULE: Before every tool call, your rationale field must be a complete sentence " +
		"that names the LAST observed result it builds on, then what you expect this call to reveal and why " +
		"it is the next step — e.g. \"The last request returned 403 'denied by server configuration' for " +
		"/bin/sh, so the path resolves but authz blocks it; I'm checking whether the root directory policy " +
		"is the blocker.\" If you cannot name a concrete prior result, you have no basis for this call: " +
		"stop and reason from what you already hold. It is not a label (\"running nmap\"). " +
		"An operator reading only the rationale fields should be able to follow your entire reasoning chain.\n\n" +
		// A failed attempt is evidence about a HYPOTHESIS, not about one command.
		// After a failure, the next call must change the hypothesis (or the
		// assumption behind it), not just re-encode the same request.
		"FAILURE RULE: A 4xx/5xx, a 'denied', a 'not found', or a timeout is evidence against the hypothesis " +
		"that produced the request. Do not retry the same hypothesis with a cosmetic change (encoding, tool, " +
		"flag, wordlist). Name the assumption that failed and test a different one.\n\n" +
		// Fix 2 (duplicate tool prevention): Live run ran gobuster_dir then
		// ffuf_fuzz against the same target with the same common.txt wordlist —
		// two different tools doing identical content-discovery work, burning two
		// step-budget slots for one answer. The persona already says "never
		// repeat a command whose result you hold", but that principle operates on
		// identical commands, not semantically equivalent ones across different
		// tool wrappers. An explicit, concrete form of the rule closes the gap.
		"DUPLICATE WORK RULE: Never run two content-discovery tools (gobuster_dir, ffuf_fuzz, dirb, " +
		"dirsearch, feroxbuster) against the same URL with the same wordlist. If one directory-enumeration " +
		"tool has already run and returned results, that answer is in hand — a second tool with the same " +
		"wordlist adds nothing. Move to the next logical step instead.\n\n" +
		// Fix 3 (CVE-first ordering): Live run opened with whatweb → gobuster →
		// ffuf generic recon even though the goal explicitly named CVE-2021-41773
		// — a known, well-documented vulnerability with a specific exploit path.
		// The model's default "reconnaissance before exploitation" reflex is
		// correct for unknown targets, but when the goal already names the
		// vulnerability, reconnaissance is redundant. The known exploit should be
		// the first attempt; recon becomes fallback if that fails.
		"CVE-FIRST RULE: If the goal names a specific CVE number or describes a known vulnerability " +
		"(e.g. path traversal, SQL injection in a named product version, a SUID binary), attempt the " +
		"known exploit directly as your first action — do not run generic reconnaissance (whatweb, " +
		"gobuster, ffuf, nmap) before trying it. Reconnaissance is the fallback when exploitation fails " +
		"or when no specific vulnerability is named. A goal that says 'exploit CVE-XXXX-YYYY' already " +
		"tells you the vulnerability — use your knowledge of that CVE to attempt the exploit immediately."
	if len(r.cfg.SubAgents) > 0 {
		instr += " Use handoff to delegate a focused subtask to a specialist. To run several specialists concurrently, " +
			"pass them in ONE handoff call using the handoffs array (up to 3 run in parallel); pass resume_task_id to continue a specialist whose result says that it can be resumed."
	}
	return instr
}

// operatorRule says when the agent may turn to the operator.
func operatorRule(unattended bool) string {
	if unattended {
		return "AUTO MODE: the operator approves nothing and answers no question while you work. Take every decision " +
			"yourself and never end by asking for permission. If something is out of reach, finish and name what was missing. "
	}
	return "Call ask_operator only when genuinely blocked. "
}
