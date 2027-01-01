#!/usr/bin/env bash
set -euo pipefail

CHART_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# The ConfigMap stores deployment.yaml as a quoted YAML scalar. Decode it
# before checking configuration keys; matching the outer manifest misses them.
extract_deployment_config() {
  python3 - "$1" "$2" <<'PY'
import json
import re
import sys
from pathlib import Path

prefix = "  deployment.yaml: "
configs = {}
for doc in re.split(r"(?m)^---[ \t]*$", Path(sys.argv[1]).read_text()):
    source = re.search(r"(?m)^# Source: [^\n]+/templates/(config-map|setup-config-map)\.yaml$", doc)
    if not source:
        continue
    name = source.group(1)
    matches = [line[len(prefix):] for line in doc.splitlines() if line.startswith(prefix)]
    if len(matches) != 1 or name in configs:
        sys.exit(f"FAIL: expected one deployment.yaml entry for {name}")
    configs[name] = json.loads(matches[0])
if set(configs) != {"config-map", "setup-config-map"}:
    sys.exit("FAIL: expected runtime and setup ConfigMaps")
for name, config in configs.items():
    Path(f"{sys.argv[2]}.{name}.yaml").write_text(config)
PY
}

helm lint "$CHART_DIR"

if ! helm template thunder "$CHART_DIR" >"$TMP/default.yaml" 2>"$TMP/default.err"; then cat "$TMP/default.err"; exit 1; fi
extract_deployment_config "$TMP/default.yaml" "$TMP/default"
for config in "$TMP/default.config-map.yaml" "$TMP/default.setup-config-map.yaml"; do
  if grep -q '^authn_provider:' "$config"; then
    echo "FAIL: default chart unexpectedly renders authn_provider"
    exit 1
  fi
done

helm template thunder "$CHART_DIR" \
  --set configuration.authnProvider.rest.enabled=true \
  --set configuration.authnProvider.rest.baseUrl=https://provider.dev.example \
  --set configuration.authnProvider.rest.credentialTypes[0]=federated \
  --set deployment.secretEnv[0].name=THUNDERID_WECHAT_PROVIDER_API_KEY \
  --set deployment.secretEnv[0].secretName=conference-dev-wechat-provider \
  --set deployment.secretEnv[0].secretKey=api-key >"$TMP/enabled.yaml" 2>"$TMP/enabled.err" || { cat "$TMP/enabled.err"; exit 1; }

extract_deployment_config "$TMP/enabled.yaml" "$TMP/enabled"
if grep -q '^authn_provider:' "$TMP/enabled.setup-config-map.yaml" ||
   grep -qF '{{.THUNDERID_WECHAT_PROVIDER_API_KEY}}' "$TMP/enabled.setup-config-map.yaml"; then
  echo "FAIL: bootstrap config must not require the REST authn provider or its API key"
  exit 1
fi
grep -q '^authn_provider:' "$TMP/enabled.config-map.yaml" || { echo 'FAIL: enabled provider block not rendered'; exit 1; }
grep -q 'credential_types:' "$TMP/enabled.config-map.yaml" || { echo 'FAIL: credential types not rendered'; exit 1; }
grep -qF 'api_key: "{{.THUNDERID_WECHAT_PROVIDER_API_KEY}}"' "$TMP/enabled.config-map.yaml" || { echo 'FAIL: exact API key placeholder not rendered'; exit 1; }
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
