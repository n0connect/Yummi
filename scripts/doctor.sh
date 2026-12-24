#!/usr/bin/env bash
set -euo pipefail
IFS=$'\n\t'

YUMMI_HOME="${YUMMI_HOME:-${HOME}/.yummi}"
status=0

check_cmd() {
  local name="$1"
  if command -v "$name" >/dev/null 2>&1; then
    echo "[ok] ${name} found"
  else
    echo "[fail] ${name} not found"
    status=1
  fi
}

check_cmd docker

if docker compose version >/dev/null 2>&1; then
  echo "[ok] docker compose available"
else
  echo "[fail] docker compose unavailable"
  status=1
fi

if docker info >/dev/null 2>&1; then
  echo "[ok] docker daemon reachable"
else
  echo "[fail] docker daemon unreachable"
  status=1
fi

os="$(uname -s)"
arch="$(uname -m)"

if [[ "${os}" == "Darwin" ]]; then
  if [[ "${arch}" == "arm64" ]]; then
    echo "[ok] platform macOS (${arch} Apple Silicon)"
  else
    echo "[warn] platform macOS (${arch}) — Apple Silicon is recommended for local model performance"
  fi
elif [[ "${os}" == "Linux" ]]; then
  if grep -qi microsoft /proc/version 2>/dev/null; then
    echo "[ok] platform Windows WSL2 (${arch})"
    if [[ "${PWD}" == /mnt/* ]]; then
      echo "[warn] running from Windows mount (${PWD}) — clone into native Linux filesystem (~/) for 10x faster disk I/O"
    fi
  else
    echo "[ok] platform Linux (${arch})"
  fi
else
  echo "[ok] platform ${os} (${arch})"
fi

for d in "${YUMMI_HOME}" "${YUMMI_HOME}/wordlists" "${YUMMI_HOME}/workspace" "${YUMMI_HOME}/payloads" "${YUMMI_HOME}/logs"; do
  if [[ -d "${d}" ]]; then
    echo "[ok] ${d}"
  else
    echo "[fail] missing ${d}"
    status=1
  fi
done


if [[ -f .yummi.conf ]]; then
  # shellcheck source=/dev/null
  set +u
  source .yummi.conf
  set -u
fi

# ── Model backend checks ──────────────────────────────────────────────────────
if [[ -n "${YUMMI_EINO_MODEL_BASE_URL:-}" ]]; then
  echo "[ok] cloud model configured (${YUMMI_EINO_MODEL_NAME:-custom} via ${YUMMI_EINO_PROVIDER:-cloud}) — local ollama not required"
else
  OLLAMA_URL="${YUMMI_OLLAMA_URL:-http://localhost:11434}"
  OLLAMA_MODEL="${YUMMI_OLLAMA_MODEL:-gpt-oss:20b}"

  if installed_models="$(curl -fsS --connect-timeout 3 "${OLLAMA_URL}/api/tags" 2>/dev/null)"; then
    echo "[ok] ollama reachable at ${OLLAMA_URL}"

    # Check if the configured model is available locally
    if grep -qF "\"${OLLAMA_MODEL}\"" <<<"${installed_models}"; then
      echo "[ok] model ${OLLAMA_MODEL} available"
    else
      echo "[warn] model ${OLLAMA_MODEL} not found — run: ollama pull ${OLLAMA_MODEL}"
      status=1
    fi

    # Check how many models are currently loaded (requires jq)
    if command -v jq >/dev/null 2>&1; then
      loaded_count=$(curl -fsS --connect-timeout 3 "${OLLAMA_URL}/api/ps" 2>/dev/null \
        | jq -r '.models | length' 2>/dev/null || echo "0")
      if [[ "${loaded_count}" -gt 1 ]]; then
        echo "[warn] ${loaded_count} models loaded simultaneously — set OLLAMA_MAX_LOADED_MODELS=1 to prevent VRAM contention"
      elif [[ "${loaded_count}" -eq 1 ]]; then
        loaded_name=$(curl -fsS --connect-timeout 3 "${OLLAMA_URL}/api/ps" 2>/dev/null \
          | jq -r '.models[0].name' 2>/dev/null || echo "unknown")
        echo "[ok] ${loaded_name} loaded in memory (single model)"
      fi
    fi
  else
    echo "[warn] ollama not reachable at ${OLLAMA_URL} — start Ollama or set YUMMI_OLLAMA_URL"
  fi

  # Recommend OLLAMA_MAX_LOADED_MODELS=1 if not already set
  if [[ "${OLLAMA_MAX_LOADED_MODELS:-}" != "1" ]]; then
    echo "[warn] OLLAMA_MAX_LOADED_MODELS is not set to 1 — multiple models may load into VRAM"
    echo "       macOS : launchctl setenv OLLAMA_MAX_LOADED_MODELS 1 && killall Ollama && open -a Ollama"
    echo "       Linux : add 'Environment=OLLAMA_MAX_LOADED_MODELS=1' to the Ollama systemd service"
  fi
fi

# ── Trust-boundary canary ─────────────────────────────────────────────────────
# On some Docker Desktop versions, traffic forwarded between two custom bridge
# networks — exactly gateway's job, moving packets between yummi_internal and
# yummi_external — is silently dropped by Docker Desktop's own VM networking
# layer whenever the source network has internal:true set (see
# docs/installation.md's Docker Desktop VM networking callout). gateway's own
# nftables rules are correct in this failure mode and never see the problem —
# the sandbox just has no working egress even after an explicit allow rule,
# which otherwise looks like a confusing, unexplained hang to the operator.
# Only meaningful once the stack is actually running.
#
# The check needs egress for one address. It asks for exactly that: the
# rules-only mode with a single 30-second rule, never allow_all. A rule alone
# would not do, because the default mode (block_all) ignores rules on purpose.
ORCH_URL="${YUMMI_ORCHESTRATOR_URL:-http://127.0.0.1:9080}"
CANARY_IP="1.1.1.1"
canary_prior_mode=""
canary_rule_id=""

gateway_api() { # method path [json]
  local request=(-fsS --connect-timeout 3 -X "$1" -H "Content-Type: application/json")
  if [[ $# -ge 3 ]]; then
    request+=(-d "$3")
  fi
  curl "${request[@]}" "${ORCH_URL}/api/v1/gateway/$2" 2>/dev/null
}

json_string() { # key: first string value of that key on stdin
  sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"
}

# Put back what the canary changed. Runs on every way out of this script, Ctrl-C
# included: a check must never leave the stack more open than it found it.
restore_gateway() {
  if [[ -n "${canary_rule_id}" ]]; then
    gateway_api DELETE "rules/${canary_rule_id}" >/dev/null \
      || echo "[warn] could not remove the canary rule; it expires by itself within 30 seconds"
    canary_rule_id=""
  fi
  if [[ -n "${canary_prior_mode}" ]]; then
    if ! gateway_api POST egress-mode "{\"mode\":\"${canary_prior_mode}\"}" >/dev/null; then
      echo "[fail] could not restore egress mode '${canary_prior_mode}' — set it in the GATEWAY tab"
      status=1
    fi
    canary_prior_mode=""
  fi
}
trap restore_gateway EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

check_trust_boundary() {
  local mode reachable=0
  mode="$(gateway_api GET egress-mode | json_string mode || true)"
  if [[ -z "${mode}" ]]; then
    echo "[warn] could not read the egress mode — skipping trust-boundary canary check"
    return
  fi
  canary_prior_mode="${mode}" # from here on restore_gateway puts it back
  if ! gateway_api POST egress-mode '{"mode":"block_except_rules"}' >/dev/null; then
    echo "[warn] could not switch the egress mode — skipping trust-boundary canary check"
    return
  fi
  canary_rule_id="$(gateway_api POST rules \
    "{\"network\":\"${CANARY_IP}/32\",\"ttl_secs\":30,\"reason\":\"doctor trust boundary canary check\"}" \
    | json_string rule_id || true)"
  if [[ -z "${canary_rule_id}" ]]; then
    echo "[warn] could not add a temporary gateway rule for the trust-boundary canary check — skipping"
    return
  fi

  # A fresh rule takes a few seconds to work (VM-layer route and ARP warm-up,
  # ~3-5s on a healthy OrbStack setup), so one early failure means nothing.
  for _attempt in 1 2 3 4 5 6; do
    if docker exec yummi-sandbox curl -fsS -m 3 -o /dev/null "https://${CANARY_IP}" >/dev/null 2>&1; then
      reachable=1
      break
    fi
    sleep 2
  done
  if [[ ${reachable} -eq 1 ]]; then
    echo "[ok] sandbox egress reaches an explicitly-allowed external target (trust boundary forwarding works)"
    return
  fi
  echo "[fail] gateway allowed ${CANARY_IP} but the sandbox still could not reach it after ~15s of retries."
  echo "       This matches a known Docker Desktop VM networking bug — traffic between the"
  echo "       internal/external bridge networks is silently dropped, even though gateway's"
  echo "       own nftables rules are correct (this is NOT a Yummi bug)."
  echo "       Fix: switch to OrbStack (https://orbstack.dev) — confirmed working end-to-end —"
  echo "       or use native Linux Docker Engine. See docs/installation.md for the full writeup."
  status=1
}

running="$(docker ps --format '{{.Names}}' 2>/dev/null || true)"
if ! grep -qx 'yummi-gateway' <<<"${running}" || ! grep -qx 'yummi-sandbox' <<<"${running}"; then
  echo "[info] gateway/sandbox not running — skipping trust-boundary canary check (run 'make start' first, then 'make doctor' again to verify forwarding)"
elif ! curl -fsS --connect-timeout 3 "${ORCH_URL}/api/v1/system/status" >/dev/null 2>&1; then
  echo "[warn] orchestrator API not reachable at ${ORCH_URL} — skipping trust-boundary canary check"
else
  check_trust_boundary
  restore_gateway # before the verdict: a failed restore counts
fi

if [[ ${status} -eq 0 ]]; then
  echo "doctor: healthy"
else
  echo "doctor: issues found"
fi

exit ${status}
