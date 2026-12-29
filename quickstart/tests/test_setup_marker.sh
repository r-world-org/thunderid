#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cp "$ROOT/../.github/docker/quickstart-entrypoint.sh" "$TMP/entrypoint.sh"
cat > "$TMP/setup.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
mkdir -p "$(dirname "$QUICKSTART_SETUP_MARKER")"
echo setup >> "$QUICKSTART_TEST_LOG"
touch "$QUICKSTART_SETUP_MARKER"
EOF
cat > "$TMP/start.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
test -f "$QUICKSTART_SETUP_MARKER"
echo start >> "$QUICKSTART_TEST_LOG"
EOF
chmod +x "$TMP/entrypoint.sh" "$TMP/setup.sh" "$TMP/start.sh"
export QUICKSTART_SETUP_MARKER="$TMP/persistent-state/setup.done"
export QUICKSTART_TEST_LOG="$TMP/calls.log"
"$TMP/entrypoint.sh"
"$TMP/entrypoint.sh"
test "$(grep -c '^setup$' "$QUICKSTART_TEST_LOG")" -eq 1
test "$(grep -c '^start$' "$QUICKSTART_TEST_LOG")" -eq 2
echo "persistent quickstart setup marker passed"
