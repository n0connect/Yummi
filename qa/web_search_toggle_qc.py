"""Real orchestrator-owned web-search toggle API/UI and sandbox tamper QC.

Verifies the orchestrator-authoritative toggle (GET/POST /api/v1/system/web-search):
- Initial UI button aria-pressed agrees with the operator API.
- Clicking the real UI toggle updates both aria-pressed and the operator API,
  and persists across a full browser reload.
- Malformed toggle payloads return HTTP 400 without mutating API or UI state.
- Planting the legacy /tmp/yummi_web_search_state file as UID 1000 inside the
  sandbox cannot re-enable research, and the real installed sandbox MCP server
  still fails closed when disabled.
"""
import json
import time
import urllib.error
import urllib.request

from browser_research_qc import BASE, MCP, api
from operator_context import UI_URL, require_operator_ui, sandbox_python

LEGACY_PATH = '/tmp/yummi_web_search_state'


def wait_button_pressed(client, expected, timeout=6.0):
    expected_str = 'true' if expected else 'false'
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        raw = client.tool(
            'browser_eval',
            {'script': "document.querySelector('.btn-web-search')?.getAttribute('aria-pressed')"},
        )
        try:
            last = json.loads(raw)
        except json.JSONDecodeError:
            last = raw
        if last == expected_str:
            return
        time.sleep(0.2)
    raise AssertionError(f'Web-search toggle aria-pressed expected {expected_str!r}, got {last!r}')


def main():
    require_operator_ui()
    initial = api('/system/web-search')['enabled']
    original_legacy = json.loads(
        sandbox_python(
            f"import base64, json, pathlib\n"
            f"p = pathlib.Path({LEGACY_PATH!r})\n"
            "print(json.dumps(base64.b64encode(p.read_bytes()).decode() if p.is_file() else None))\n"
        )
    )
    client = MCP()
    try:
        # 1. Initial UI aria-pressed matches operator API state.
        client.tool('browser_open', {'url': UI_URL, 'headless': True})
        client.tool('browser_interact', {'action': 'wait_for_selector', 'selector': '.btn-web-search', 'duration': 10})
        wait_button_pressed(client, initial)

        # 2. Clicking the real UI toggle flips aria-pressed and orchestrator API.
        toggled = not initial
        client.tool('browser_interact', {'action': 'click', 'selector': '.btn-web-search'})
        wait_button_pressed(client, toggled)
        assert api('/system/web-search')['enabled'] is toggled, 'Operator API did not reflect UI toggle'

        # 3. Reloading the UI preserves the orchestrator-backed toggle state.
        client.tool('browser_open', {'url': UI_URL, 'headless': True})
        client.tool('browser_interact', {'action': 'wait_for_selector', 'selector': '.btn-web-search', 'duration': 10})
        wait_button_pressed(client, toggled)

        # 4. Malformed toggle payload returns HTTP 400 and leaves state/UI intact.
        bad_req = urllib.request.Request(
            BASE + '/system/web-search',
            data=b'{"enabled":"not-a-bool"}',
            headers={'Content-Type': 'application/json'},
            method='POST',
        )
        try:
            urllib.request.urlopen(bad_req, timeout=10)
            raise AssertionError('Malformed web-search toggle payload unexpectedly succeeded')
        except urllib.error.HTTPError as err:
            assert err.code == 400, f'Expected HTTP 400 for malformed toggle payload, got {err.code}'
        assert api('/system/web-search')['enabled'] is toggled
        wait_button_pressed(client, toggled)

        # 5. Disable via operator API, plant legacy /tmp tamper file as UID 1000,
        #    and verify real sandbox-MCP web_search stays fail-closed.
        api('/system/web-search', {'enabled': False})
        assert api('/system/web-search')['enabled'] is False
        sandbox_python(f"import pathlib; pathlib.Path({LEGACY_PATH!r}).write_text('true\\n')")
        assert api('/system/web-search')['enabled'] is False

        disabled = json.loads(sandbox_python('''import json, select, subprocess, time
p = subprocess.Popen(
    ['/usr/local/bin/yummi-sandbox-mcp'],
    stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
)
def call(i, method, params):
    p.stdin.write(json.dumps(dict(jsonrpc='2.0', id=i, method=method, params=params)) + '\\n')
    p.stdin.flush()
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        if not select.select([p.stdout], [], [], 1)[0]:
            continue
        line = p.stdout.readline()
        if not line:
            raise RuntimeError('Actual sandbox MCP transport closed')
        value = json.loads(line)
        if value.get('id') == i:
            return value
    raise TimeoutError('Actual sandbox MCP response timed out')
try:
    call(1, 'initialize', dict(protocolVersion='2025-03-26', capabilities={}, clientInfo=dict(name='operator-toggle-qc', version='1')))
    p.stdin.write(json.dumps(dict(jsonrpc='2.0', method='notifications/initialized')) + '\\n')
    p.stdin.flush()
    print(json.dumps(call(2, 'tools/call', dict(name='web_search', arguments=dict(query='openssh release notes')))))
finally:
    p.stdin.close()
    try:
        p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.terminate()
        p.wait(timeout=5)
'''))
        result = disabled.get('result', {})
        text = '\n'.join(c.get('text', '') for c in result.get('content', []) if c.get('type') == 'text')
        assert result.get('isError') is True and 'disabled' in text.lower(), text

        print(json.dumps({
            'status': 'passed',
            'checks': [
                'initial UI aria-pressed matches operator API',
                'real UI click toggles aria-pressed and operator API',
                'toggle state persists across full browser reload',
                'malformed toggle payload returns HTTP 400 without mutating state',
                'legacy /tmp/yummi_web_search_state tamper cannot enable web search',
                'actual sandbox disabled MCP web_search fails closed',
            ],
        }), flush=True)
    finally:
        try:
            api('/system/web-search', {'enabled': initial})
        finally:
            restore = (
                f"import pathlib; pathlib.Path({LEGACY_PATH!r}).unlink(missing_ok=True)"
                if original_legacy is None
                else f"import base64, pathlib; pathlib.Path({LEGACY_PATH!r}).write_bytes(base64.b64decode({original_legacy!r}))"
            )
            try:
                sandbox_python(restore)
            finally:
                client.close()


if __name__ == '__main__':
    main()
