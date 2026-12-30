#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

sed \
  -e 's#sha256:<approved-combined-quickstart-image-digest>#sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa#' \
  -e 's#<64-character-sha256-hex-of-the-same-secret>#aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa#' \
  -e 's#https://<new-cp-management-origin>#https://admin.example.test#' \
  "$ROOT/values-production-example.yaml" > "$TMP/values.yaml"

helm lint "$ROOT" -f "$TMP/values.yaml"
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" > "$TMP/rendered.yaml"
helm template thunder "$ROOT" --namespace thunder --is-upgrade -f "$TMP/values.yaml" > "$TMP/rendered-upgrade.yaml"
grep -q "helm.sh/hook: pre-install,pre-upgrade" "$TMP/rendered-upgrade.yaml"

grep -q 'name: thunder-deployment' "$TMP/rendered.yaml"
grep -q 'name: thunder-service' "$TMP/rendered.yaml"
grep -q 'name: thunder-cp-service' "$TMP/rendered.yaml"
if grep -q 'name: thunder-pln87-private-tls' "$TMP/rendered.yaml"; then
  echo "the existing PLN-87 Service must remain externally managed" >&2
  exit 1
fi
grep -q 'containerPort: 8443' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-config' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-server' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-client-ca' "$TMP/rendered.yaml"
grep -q 'openchoreo-control-application' "$TMP/rendered.yaml"
grep -q 'backstage-oidc-application' "$TMP/rendered.yaml"
grep -q 'dp-applications-dir' "$TMP/rendered.yaml"
grep -q '/opt/thunderid-quickstart/dp/config/resources/applications/openchoreo-control.yaml' "$TMP/rendered.yaml"
grep -q '/opt/thunderid-quickstart/dp/config/resources/applications/backstage-oidc.yaml' "$TMP/rendered.yaml"
grep -q 'QUICKSTART_SETUP_MARKER' "$TMP/rendered.yaml"
grep -A1 'name: QUICKSTART_MIGRATED_BOOTSTRAP' "$TMP/rendered.yaml" | grep -q 'value: "true"'
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --set persistence.requirePrepopulated=false > "$TMP/fresh.yaml"
grep -A1 'name: QUICKSTART_MIGRATED_BOOTSTRAP' "$TMP/fresh.yaml" | grep -q 'value: "false"'
grep -q 'management_api_key_hash' "$TMP/rendered.yaml"
grep -q 'audience: "https://admin.example.test/mcp"' "$TMP/rendered.yaml"
grep -q 'DP database claim is empty but persistence.requirePrepopulated=true' "$TMP/rendered.yaml"
grep -q 'CP database claim is empty but persistence.requirePrepopulated=true' "$TMP/rendered.yaml"

if helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --set replicaCount=2 > /dev/null 2>&1; then
  echo "replicaCount=2 must fail for the SQLite Quickstart pair" >&2
  exit 1
fi

echo "Quickstart Helm render assertions passed."
