---
name: software-presence
description: Senior binary presence and version auditing — verify command-line utilities and report version or explicit absence in one atomic step.
metadata:
    origin: builtin
    source: persona/v0.1/skills/software-presence/SKILL.md
    tools: command, printf
    triggers: software presence, check binary, kurulu mu, installed, version, binary check
    version: 3.0.0
---
Perform software presence and version discovery as one atomic probe with guaranteed exit-0 semantics:
- Command pattern:
  `for bin in mysql psql sqlite3 nmap python3; do if command -v "$bin" >/dev/null 2>&1; then printf '%s: ' "$bin"; "$bin" --version 2>&1 | head -n 1; else printf '%s: not installed\n' "$bin"; fi; done`
- Records an explicit status line for every evaluated utility without failing the step on missing binaries.
- Avoid splitting detection, execution, and interpretation across multiple plan turns.

## Sources

- persona:software-presence-v3
