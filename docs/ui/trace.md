# Trace workbench

Trace uses equal-height cards (340 px desktop, 320 px mobile). Card headings
and counts remain outside the independently scrollable content region. Regions
are keyboard-focusable; lists no longer introduce a second vertical scrollbar.
Findings occupies a normal grid cell instead of leaving a preceding row partly
empty. Runtime capability cards remain visible while loading or unavailable.

Loading and failed reads are shown explicitly, with retry. Failed refreshes
retain previous records; aborted or older requests cannot overwrite newer ones.
Activity replay is deduplicated and bounded. Long activity descriptions wrap.

QA: run `qa/trace_qc.py` in the disposable operator-UI QA image
(`qa/Dockerfile.operator-ui`, sharing the `yummi-ui` network namespace as UID
1000 with `YUMMI_QC_CONTEXT=operator-ui` — it explicitly refuses to run inside
`yummi-sandbox`; see `qa/README.md`). Default mode checks desktop/mobile card
height and content scrolling. `--errors` uses an actually rejected session URL
to verify visible API errors. No replacement providers or mocked browser
components are used.
