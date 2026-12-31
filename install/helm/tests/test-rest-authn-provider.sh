#!/usr/bin/env bash
set -euo pipefail

CHART_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# The ConfigMap stores deployment.yaml as a quoted YAML scalar. Decode it
# before checking configuration keys; matching the outer manifest misses them.
extract_deployment_config() {
  python3 - "$1" <<'PY'
import json
import sys
from pathlib import Path

prefix = "  deployment.yaml: "
matches = [line[len(prefix):] for line in Path(sys.argv[1]).read_text().splitlines()
           if line.startswith(prefix)]
# Both the normal ConfigMap and the default-enabled setup hook render
# the same deployment.yaml template. Reject a missing or divergent entry.
if len(matches) != 2:
    sys.exit(f"FAIL: expected runtime and setup deployment.yaml entries, got {len(matches)}")
configs = [json.loads(match) for match in matches]
if configs[0] != configs[1]:
    sys.exit("FAIL: runtime and setup deployment.yaml configurations differ")
sys.stdout.write(configs[0])
PY
}

helm lint "$CHART_DIR"

if ! helm template thunder "$CHART_DIR" >"$TMP/default.yaml" 2>"$TMP/default.err"; then cat "$TMP/default.err"; exit 1; fi
extract_deployment_config "$TMP/default.yaml" >"$TMP/default.config.yaml"
if grep -q '^authn_provider:' "$TMP/default.config.yaml"; then
  echo "FAIL: default chart unexpectedly renders authn_provider"
  exit 1
fi

helm template thunder "$CHART_DIR" \
  --set configuration.authnProvider.rest.enabled=true \
  --set configuration.authnProvider.rest.baseUrl=https://provider.dev.example \
  --set configuration.authnProvider.rest.credentialTypes[0]=federated \
  --set deployment.secretEnv[0].name=THUNDERID_WECHAT_PROVIDER_API_KEY \
  --set deployment.secretEnv[0].secretName=conference-dev-wechat-provider \
  --set deployment.secretEnv[0].secretKey=api-key >"$TMP/enabled.yaml" 2>"$TMP/enabled.err" || { cat "$TMP/enabled.err"; exit 1; }

extract_deployment_config "$TMP/enabled.yaml" >"$TMP/enabled.config.yaml"
grep -q '^authn_provider:' "$TMP/enabled.config.yaml" || { echo 'FAIL: enabled provider block not rendered'; exit 1; }
grep -q 'credential_types:' "$TMP/enabled.config.yaml" || { echo 'FAIL: credential types not rendered'; exit 1; }
grep -qF 'api_key: "{{.THUNDERID_WECHAT_PROVIDER_API_KEY}}"' "$TMP/enabled.config.yaml" || { echo 'FAIL: exact API key placeholder not rendered'; exit 1; }
grep -A4 -F -- '- name: THUNDERID_WECHAT_PROVIDER_API_KEY' "$TMP/enabled.yaml" >"$TMP/provider-secret-env.yaml"
grep -q 'valueFrom:' "$TMP/provider-secret-env.yaml"
grep -q 'secretKeyRef:' "$TMP/provider-secret-env.yaml"
grep -q 'name: conference-dev-wechat-provider' "$TMP/provider-secret-env.yaml"
grep -q 'key: api-key' "$TMP/provider-secret-env.yaml"

if helm template thunder "$CHART_DIR" \
  --set configuration.authnProvider.rest.enabled=true \
  --set configuration.authnProvider.rest.baseUrl=https://provider.dev.example \
  --set configuration.authnProvider.rest.credentialTypes[0]=federated \
  >"$TMP/missing-secret.yaml" 2>"$TMP/missing-secret.err"; then
  echo "FAIL: chart accepted enabled REST provider without a Secret-backed API key"
  exit 1
fi
grep -q 'deployment.secretEnv must source THUNDERID_WECHAT_PROVIDER_API_KEY' "$TMP/missing-secret.err"

echo "HELM_REST_AUTHN_PROVIDER_TESTS_PASS"
