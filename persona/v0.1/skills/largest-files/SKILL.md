---
name: largest-files
description: Senior regular file storage analysis — find and rank the largest regular files under an explicit path in one atomic step.
metadata:
    origin: builtin
    source: persona/v0.1/skills/largest-files/SKILL.md
    tools: find, sort, head
    triggers: largest files, largest 3 files, en büyük 3 dosya, büyük 3 dosya, /var
    version: 3.0.0
---
Execute storage analysis and large-file discovery as a single atomic evidence pipeline with zero redundant steps:
- Use POSIX printf formatting to rank regular files:
  `find <path> -type f -printf '%s\t%p\n' 2>/dev/null | sort -nr | head -3`
- Output format preserves raw byte size and absolute path.
- Anti-patterns to avoid:
  • Do not use `du <path>/*` (ranks directories and fails on deep file trees).
  • Do not split discovery, sorting, and interpretation into multiple plan steps.
  • Filter pseudo-filesystems (`/proc`, `/sys`) when searching root (`/`).

## Sources

- persona:largest-files-v3
