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
# Exercise the real packaged setup independently of the entrypoint lifecycle stubs above.
REAL="$TMP/real-quickstart"
mkdir -p "$REAL/dp/database" "$REAL/cp/database"
cp "$ROOT/setup.sh" "$REAL/setup.sh"
cp "$ROOT/bootstrap.sh" "$REAL/quickstart-bootstrap.sh"
# If a migrated-mode guard regresses, stop before touching real ports or invoking a plane.
cat >> "$REAL/quickstart-bootstrap.sh" <<'EOF'
kill_port() {
    echo "unexpected downstream bootstrap" >&2
    exit 99
}
EOF
touch "$REAL/already-setup.done"
QUICKSTART_SETUP_MARKER="$REAL/already-setup.done" QUICKSTART_SKIP_SETUP_IF_MARKED=true \
  bash "$REAL/setup.sh" > "$TMP/setup-skip.log"
grep -q "skipping one-time setup" "$TMP/setup-skip.log"

expect_migration_failure() {
    local expected="$1" log="$2"
    if QUICKSTART_SETUP_MARKER="$REAL/absent-marker" QUICKSTART_SKIP_SETUP_IF_MARKED=false \
      QUICKSTART_MIGRATED_BOOTSTRAP=true bash "$REAL/setup.sh" > "$log" 2>&1; then
        echo "migration guard unexpectedly passed: $expected" >&2
        exit 1
    fi
    grep -Fq "$expected" "$log"
    if grep -q "unexpected downstream bootstrap" "$log"; then
        echo "migration guard ran downstream bootstrap" >&2
        exit 1
    fi
    test ! -e "$REAL/absent-marker"
}
# CI's native runner already requires sqlite3. Fail explicitly rather than skipping SQL cases.
command -v sqlite3 >/dev/null
expect_migration_failure "Missing prepopulated migration database" "$TMP/migration-empty.log"

for db in "$REAL"/dp/database/{configdb,entitydb,runtime_persistent,runtime_transient}.db \
          "$REAL"/cp/database/{configdb,entitydb}.db; do
    sqlite3 "$db" 'CREATE TABLE fixture (id TEXT);'
done
# A six-file seed from the previous contract must fail explicitly before bootstrap.
expect_migration_failure "Missing prepopulated migration database: cp/database/runtime_persistent.db" "$TMP/migration-cp-runtime-missing.log"
sqlite3 "$REAL/cp/database/runtime_persistent.db" 'CREATE TABLE fixture (id TEXT);'
sqlite3 "$REAL/cp/database/entitydb.db" 'CREATE TABLE ENTITY (DEPLOYMENT_ID TEXT, ID TEXT);'
expect_migration_failure "Migration bootstrap cannot inspect CP entity runtime state" "$TMP/migration-cp-runtime-schema.log"
sqlite3 "$REAL/cp/database/runtime_persistent.db" 'CREATE TABLE ENTITY_RUNTIME_DATA (DEPLOYMENT_ID TEXT, ENTITY_ID TEXT);'
sqlite3 "$REAL/cp/database/entitydb.db" "INSERT INTO ENTITY VALUES ('fixture-deployment','fixture-entity');"
expect_migration_failure "Migration bootstrap CP entity runtime state coverage mismatch" "$TMP/migration-cp-runtime-coverage.log"
sqlite3 "$REAL/cp/database/runtime_persistent.db" "INSERT INTO ENTITY_RUNTIME_DATA VALUES ('fixture-deployment','wrong-entity');"
expect_migration_failure "Migration bootstrap CP entity runtime state coverage mismatch" "$TMP/migration-cp-runtime-wrong-id.log"
sqlite3 "$REAL/cp/database/runtime_persistent.db" "UPDATE ENTITY_RUNTIME_DATA SET ENTITY_ID='fixture-entity';"
# Schema drift or unreadable query must fail before any setup.
expect_migration_failure "Migration bootstrap cannot inspect RESOURCE_SERVER" "$TMP/migration-query.log"
sqlite3 "$REAL/dp/database/configdb.db" 'CREATE TABLE RESOURCE_SERVER (ID TEXT); CREATE TABLE ROLE (ID TEXT);'
sqlite3 "$REAL/dp/database/entitydb.db" 'CREATE TABLE ENTITY (ID TEXT);'
check_duplicate() {
    local db="$1" resource="$2" id="$3"
    sqlite3 "$db" "INSERT INTO $resource (ID) VALUES ('$id');"
    expect_migration_failure "Migration bootstrap refuses existing $resource $id" "$TMP/migration-$resource.log"
    test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM $resource WHERE ID='$id'")" = 1
    sqlite3 "$db" "DELETE FROM $resource WHERE ID='$id';"
}
check_duplicate "$REAL/dp/database/configdb.db" RESOURCE_SERVER 01900000-0000-7000-8000-000000000021
check_duplicate "$REAL/dp/database/configdb.db" ROLE 01900000-0000-7000-8000-0000000000f6
check_duplicate "$REAL/dp/database/entitydb.db" ENTITY 01900000-0000-7000-8000-0000000000f2
# A valid seed reaches (but does not execute) downstream setup.
if QUICKSTART_SETUP_MARKER="$REAL/absent-marker" QUICKSTART_SKIP_SETUP_IF_MARKED=false \
  QUICKSTART_MIGRATED_BOOTSTRAP=true bash "$REAL/setup.sh" > "$TMP/migration-valid.log" 2>&1; then
    echo "expected downstream sentinel" >&2
    exit 1
fi
grep -q "unexpected downstream bootstrap" "$TMP/migration-valid.log"
test ! -e "$REAL/absent-marker"
echo "persistent quickstart setup marker and migrated seed guards passed"
