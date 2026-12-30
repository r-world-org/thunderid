#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/dp"
cp "$ROOT/bootstrap.sh" "$TMP/bootstrap.sh"
KEY="test-quickstart-gateway-key"
HASH="$(printf '%s' "$KEY" | openssl dgst -sha256 | awk '{print $NF}')"

cat > "$TMP/dp/deployment.yaml" <<EOF
server:
  security:
    management_api_key_hash: "$HASH"
EOF
before="$(shasum -a 256 "$TMP/dp/deployment.yaml" | awk '{print $1}')"
(
  cd "$TMP"
  source ./bootstrap.sh
  export QUICKSTART_GATEWAY_KEY="$KEY"
  export QUICKSTART_GATEWAY_KEY_HASH="$HASH"
  export QUICKSTART_CONFIG_READONLY=true
  new_gateway_key
  trust_gateway_key
)
after="$(shasum -a 256 "$TMP/dp/deployment.yaml" | awk '{print $1}')"
test "$before" = "$after"

if (
  cd "$TMP"
  source ./bootstrap.sh
  export QUICKSTART_GATEWAY_KEY="$KEY"
  export QUICKSTART_GATEWAY_KEY_HASH="incorrect"
  new_gateway_key
) 2>/dev/null; then
  echo "expected mismatched gateway key hash to fail" >&2
  exit 1
fi

cat > "$TMP/dp/deployment.yaml" <<EOF
server:
  security:
    token_revocation:
      enabled: false
EOF
(
  cd "$TMP"
  source ./bootstrap.sh
  export QUICKSTART_GATEWAY_KEY="$KEY"
  unset QUICKSTART_GATEWAY_KEY_HASH || true
  unset QUICKSTART_CONFIG_READONLY || true
  new_gateway_key
  trust_gateway_key
)
grep -q "management_api_key_hash: \"$HASH\"" "$TMP/dp/deployment.yaml"
echo "quickstart bootstrap key contract passed"
