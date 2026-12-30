#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
mkdir "$TMP/bin"
cp "$ROOT/../.github/docker/quickstart-entrypoint.sh" "$TMP/bin/entrypoint.sh"
export QUICKSTART_HOME="$TMP"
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
chmod +x "$TMP/bin/entrypoint.sh" "$TMP/setup.sh" "$TMP/start.sh"
export QUICKSTART_SETUP_MARKER="$TMP/persistent-state/setup.done"
export QUICKSTART_TEST_LOG="$TMP/calls.log"
"$TMP/bin/entrypoint.sh"
"$TMP/bin/entrypoint.sh"
test "$(grep -c '^setup$' "$QUICKSTART_TEST_LOG")" -eq 1
test "$(grep -c '^start$' "$QUICKSTART_TEST_LOG")" -eq 2
# The Helm pre-install/pre-upgrade hook must not rerun bootstrap when a retained PVC
# already carries the completion marker.
cp "$ROOT/setup.sh" "$TMP/setup.sh"
touch "$TMP/already-setup.done"
QUICKSTART_SETUP_MARKER="$TMP/already-setup.done" QUICKSTART_SKIP_SETUP_IF_MARKED=true \
  bash "$TMP/setup.sh" > "$TMP/setup-skip.log"
grep -q "skipping one-time setup" "$TMP/setup-skip.log"
# Explicit migrated mode must refuse an empty seed before invoking any setup.
cp "$ROOT/bootstrap.sh" "$TMP/quickstart-bootstrap.sh"
mkdir -p "$TMP/dp/database" "$TMP/cp/database"
if QUICKSTART_SETUP_MARKER="$TMP/absent-marker" QUICKSTART_MIGRATED_BOOTSTRAP=true \
  bash "$TMP/setup.sh" > "$TMP/migration-empty.log" 2>&1; then
    echo "empty migration seed must fail" >&2
    exit 1
fi
grep -Eq 'Missing prepopulated migration database|Migration bootstrap requires sqlite3' "$TMP/migration-empty.log"
echo "persistent quickstart setup marker and idempotent setup hook passed"
