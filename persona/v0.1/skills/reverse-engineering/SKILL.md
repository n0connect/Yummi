---
name: reverse-engineering
description: Senior static and dynamic binary analysis, executable vulnerability auditing, decompilation, and firmware unpacking.
metadata:
    origin: builtin
    source: persona/v0.1/skills/reverse-engineering/SKILL.md
    tools: file, checksec, readelf, strings, radare2, objdump, strace, ltrace, binwalk, gdb, rea_list_tools, rea_call_tool
    triggers: reverse engineer, reversing, binary, disassemble, decompile, radare2, r2, checksec, gdb, strace, ltrace, binwalk, objdump, readelf, malware, elf, rea, android, apk, electron, frida, go binary, rust binary, wasm
    version: 3.1.0
---
Analyze native binaries and firmware methodically from static triage to deep disassembly and controlled dynamic tracing.
Never execute an untrusted binary without sandbox isolation.

1. BINARY ARCHITECTURE & MITIGATION TRIAGE (Static):
   - Identify binary architecture, endianness, and dynamic linking:
     `file <binary>`
   - Audit binary protections (RELRO, Stack Canary, NX, PIE, ASLR):
     `checksec_audit(file=<binary>)`
     • Missing Canary: vulnerable to stack buffer overflows.
     • No NX / Executable Stack: shellcode execution on the stack.
     • Partial RELRO / No PIE: static GOT addresses suitable for GOT overwrite.
   - Inspect headers and shared library dependencies:
     `readelf -h <binary>` and `readelf -d <binary>`

2. STRING & SYMBOL SIGNAL EXTRACTION:
   - Extract high-signal ASCII/Unicode strings (URLs, IPs, API keys, paths, formatting strings):
     `strings -a -n 6 <binary> | grep -E 'http|admin|key|secret|pass|token|api|debug|flag|/bin/'`
   - Dump exported, imported, and internal function symbols:
     `readelf -s --wide <binary>` and `nm -D <binary>`
   - Flag dangerous C runtime API imports:
     `strcpy`, `strcat`, `sprintf`, `vsprintf`, `gets`, `system`, `popen`, `execve`.

3. DISASSEMBLY & CONTROL-FLOW WITH RADARE2:
   - Analyze functions and disassemble the main routine non-interactively:
     `radare2_disasm(file=<binary>, command="aaa; afl")` (list all identified functions)
     `radare2_disasm(file=<binary>, command="aaa; s main; pdf")` (disassemble main function)
   - Trace cross-references (xrefs) to sensitive strings and dangerous APIs:
     `radare2_disasm(file=<binary>, command="aaa; iz")` (list data section strings)
     `radare2_disasm(file=<binary>, command="aaa; axt @@ str.*")` (trace string cross-references)
     `radare2_disasm(file=<binary>, command="aaa; axt sym.imp.system")` (trace callers of system())

4. DYNAMIC BEHAVIORAL TRACING (Controlled Sandbox Execution):
   - Trace system calls (file access, network sockets, child process spawning):
     `strace -f -e trace=file,network,process,desc -o /home/pentester/work/strace.log <binary> <args>`
   - Trace dynamic library calls and string comparisons:
     `ltrace -f -s 128 -e malloc+free+strcmp+strncmp+strcpy+system+execve <binary> <args>`

5. FIRMWARE & EMBEDDED PAYLOAD UNPACKING:
   - Scan and extract embedded files, archives, and compressed file systems:
     `binwalk -Me <binary_or_firmware>`

6. STRUCTURED FINDINGS & REMEDIATION GUIDANCE:
   - Document exact virtual memory offsets (`0x08048450`), function names, or evidence strings.
   - Categorize findings: Hardcoded Secrets, Missing Stack Protections (No Canary / RWX Segments),
     Command Injection sinks, Memory Corruption risks, or Suspicious Network Communications.

7. EXTENDED ANALYSIS VIA REA (beyond native ELF — Android/APK, Electron/JS, Go/Rust
   metadata, model files, WASM, EVM bytecode, firmware, and dynamic instrumentation):
   - REA (morluto/rea) is bridged, not wrapped: it exposes ~230 of its own tools over its
     own MCP server, far more than any one list here could stay accurate against as it
     evolves. Always discover before calling — never guess a REA tool name or its argument
     shape:
     `rea_list_tools()` for the full catalog, or `rea_list_tools(name_filter="android")` /
     `name_filter="frida"` / `name_filter="pe_"` etc. to narrow a ~230-tool list down to the
     target's actual kind. The result also carries REA's own usage guidance (session model,
     when to call its close_binary equivalent) — read it, don't skip it.
   - Reach for REA specifically when the target isn't a plain native ELF this skill's other
     tools already cover well: Android APKs, iOS/Electron/JS applications, Go/Rust binary
     metadata, GGUF/safetensors model files, WASM modules, EVM bytecode, or firmware images
     needing extraction before the steps above apply.
   - Call the chosen tool with `rea_call_tool(tool_name="<name>", arguments={...})`, using
     the exact argument names rea_list_tools reported for it.
   - Full native decompilation/pseudocode through REA needs a configured engine (Ghidra,
     Hopper, or IDA) that is NOT installed in this sandbox by default — a call that needs one
     fails fast with a clear provider_unavailable error rather than hanging. For plain ELF
     pseudocode without that, radare2_disasm above is already available and installed.

## Working method

- Never execute untrusted or unknown binaries dynamically without strict container isolation and tracing.
- Detect packing, obfuscation, or anti-debugging mechanisms (UPX, ptrace checks, timing traps) early.
- Decompile critical functions to C-like pseudocode to trace untrusted input reaching memory-unsafe sinks.
- Correlate binary analysis findings with reproducible input vectors and proof-of-concept specifications.
- Cover x86/x64, ARM and MIPS; check entropy and section headers, detect UPX, ptrace checks and timing traps early, and trace untrusted input into memory-unsafe sinks.

## Sources

- persona:reverse-engineering-v3
