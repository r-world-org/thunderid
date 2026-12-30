#!/usr/bin/env bash
set -euo pipefail

CHART_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

helm lint "$CHART_DIR"

if ! helm template thunder "$CHART_DIR" >"$TMP/default.yaml" 2>"$TMP/default.err"; then cat "$TMP/default.err"; exit 1; fi
if grep -q '^authn_provider:' "$TMP/default.yaml"; then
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

grep -q 'authn_provider:' "$TMP/enabled.yaml" || { echo 'FAIL: enabled provider block not rendered'; exit 1; }
grep -q 'credential_types:' "$TMP/enabled.yaml" || { echo 'FAIL: credential types not rendered'; exit 1; }
grep -q 'api_key: "{{.THUNDERID_WECHAT_PROVIDER_API_KEY}}"' "$TMP/enabled.yaml" || { echo 'FAIL: secret placeholder not rendered'; exit 1; }
grep -q 'name: THUNDERID_WECHAT_PROVIDER_API_KEY' "$TMP/enabled.yaml"
grep -q 'secretKeyRef:' "$TMP/enabled.yaml"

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
