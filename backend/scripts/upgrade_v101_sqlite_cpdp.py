#!/usr/bin/env python3
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
"""Build an isolated v1.0.1 SQLite -> v2 Data Plane database set.

The source files are opened read-only and copied with SQLite's online backup API.
The script never updates the source databases. It writes four migrated Data Plane
DBs into a new, empty output directory. The Control Plane receives matching config
and entity seeds plus a fresh native runtime_persistent schema containing only migrated
entity account state, never copied Data Plane sessions or transient runtime data.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import sqlite3
import sys
import tempfile
import unicodedata
from pathlib import Path
from contextlib import closing
from typing import Any

DB_NAMES = ("configdb", "entitydb", "runtime_persistent", "runtime_transient")
OLD_ONLY_ALLOWED = {
    "entitydb": {"ENTITY": {"STATE"}},
    "configdb": {"PRESENTATION_DEFINITION": {"ENFORCE_TRUSTED_ISSUER"}},
}
CUSTOM_REQUIRED = {
    "configdb": {
        "ENTITY_TYPES": {"HANDLE"},
        "FLOW": {"OU_ID"},
        "IDP": {"OU_ID"},
        "ROLE_ASSIGNMENT": {"ASSIGNMENT_OU_ID", "SHARING_POLICY_ID"},
    }
}


def fail(message: str) -> None:
    raise RuntimeError(message)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def tables(db: sqlite3.Connection) -> list[str]:
    return [
        row[0]
        for row in db.execute(
            "SELECT name FROM sqlite_master WHERE type='table' "
            "AND name NOT LIKE 'sqlite_%' ORDER BY name"
        )
    ]


def columns(db: sqlite3.Connection, table: str) -> dict[str, tuple[Any, ...]]:
    return {row[1]: row for row in db.execute(f'PRAGMA table_info("{table}")')}


def row_count(db: sqlite3.Connection, table: str) -> int:
    return int(db.execute(f'SELECT COUNT(*) FROM "{table}"').fetchone()[0])


def online_backup(source: Path, destination: Path) -> None:
    if not source.is_file():
        fail(f"Source database does not exist: {source}")
    # A standalone SQLite online-backup output may retain journal_mode=WAL without
    # carrying its transient -wal/-shm sidecars. In that case immutable=1 lets SQLite
    # read the self-contained snapshot without trying to create a shared-memory file.
    has_sidecars = Path(str(source) + "-wal").exists() or Path(str(source) + "-shm").exists()
    uri = f"file:{source}?mode=ro" if has_sidecars else f"file:{source}?mode=ro&immutable=1"
    src = sqlite3.connect(uri, uri=True)
    dst = sqlite3.connect(destination)
    try:
        src.backup(dst)
        result = dst.execute("PRAGMA quick_check").fetchone()[0]
        if result != "ok":
            fail(f"SQLite backup quick_check failed for {source.name}: {result}")
    finally:
        dst.close()
        src.close()


def slug(value: str) -> str:
    value = unicodedata.normalize("NFKD", value).encode("ascii", "ignore").decode()
    value = re.sub(r"[^a-zA-Z0-9]+", "-", value.lower()).strip("-")
    return value[:100]


def default_ou_id(entity_db: sqlite3.Connection, requested: str | None) -> str:
    rows = entity_db.execute(
        'SELECT OU_ID FROM "ORGANIZATION_UNIT" ORDER BY OU_ID'
    ).fetchall()
    ids = [row[0] for row in rows]
    if len(ids) != 1:
        fail(
            "Automatic migration requires exactly one source OU. Multiple OUs need an "
            "explicit per-Flow/per-IDP OU mapping; --default-ou-id cannot safely collapse "
            "multiple OUs into one."
        )
    if requested and requested != ids[0]:
        fail(f"Requested default OU {requested!r} does not match the single source OU {ids[0]!r}")
    return ids[0]


def entity_type_handles(config_db: sqlite3.Connection) -> dict[str, str]:
    result: dict[str, str] = {}
    seen: set[tuple[str, str]] = set()
    for entity_id, category, name in config_db.execute(
        'SELECT ID, CATEGORY, NAME FROM "ENTITY_TYPES" ORDER BY CATEGORY, NAME, ID'
    ):
        handle = slug(name)
        if not handle:
            fail(f"Cannot derive a stable entity-type handle for ID {entity_id}")
        key = (category, handle)
        if key in seen:
            fail(
                f"Entity type handle collision for category {category!r}, "
                f"derived handle {handle!r}; explicit mapping is required."
            )
        seen.add(key)
        result[entity_id] = handle
    return result


def assignment_ou_map(
    config_db: sqlite3.Connection, entity_db: sqlite3.Connection
) -> dict[tuple[str, str], str]:
    result: dict[tuple[str, str], str] = {}
    for assignee_type, assignee_id in config_db.execute(
        'SELECT ASSIGNEE_TYPE, ASSIGNEE_ID FROM "ROLE_ASSIGNMENT"'
    ):
        table = "ENTITY" if assignee_type == "entity" else '"GROUP"' if assignee_type == "group" else None
        if table is None:
            fail(f"Unknown ROLE_ASSIGNMENT assignee type: {assignee_type!r}")
        row = entity_db.execute(
            f"SELECT OU_ID FROM {table} WHERE ID = ?", (assignee_id,)
        ).fetchone()
        if row is None:
            fail(
                f"ROLE_ASSIGNMENT {assignee_type}:{assignee_id} has no matching "
                "entity/group; refusing to invent ASSIGNMENT_OU_ID."
            )
        result[(assignee_type, assignee_id)] = row[0]
    return result


def copy_table(
    source: sqlite3.Connection,
    target: sqlite3.Connection,
    db_name: str,
    table: str,
    ou_id: str,
    handles: dict[str, str],
    assignment_ous: dict[tuple[str, str], str],
) -> int:
    old_cols = columns(source, table)
    new_cols = columns(target, table)
    allowed_removed = OLD_ONLY_ALLOWED.get(db_name, {}).get(table, set())
    removed = set(old_cols) - set(new_cols)
    unexpected_removed = removed - allowed_removed
    if unexpected_removed:
        fail(f"{db_name}.{table}: unmapped source columns: {sorted(unexpected_removed)}")
    if table == "PRESENTATION_DEFINITION" and "ENFORCE_TRUSTED_ISSUER" in old_cols:
        active = source.execute(
            'SELECT COUNT(*) FROM "PRESENTATION_DEFINITION" '
            'WHERE ENFORCE_TRUSTED_ISSUER IS NOT NULL AND ENFORCE_TRUSTED_ISSUER <> 0'
        ).fetchone()[0]
        if active:
            fail(
                "PRESENTATION_DEFINITION.ENFORCE_TRUSTED_ISSUER contains enabled rows; "
                "map these explicitly to v2 TRUSTED_AUTHORITIES before migration."
            )

    insert_columns = list(new_cols)
    source_columns = set(old_cols)
    placeholders = ",".join("?" for _ in insert_columns)
    sql = f'INSERT INTO "{table}" ({",".join(chr(34)+c+chr(34) for c in insert_columns)}) VALUES ({placeholders})'
    rows = source.execute(f'SELECT * FROM "{table}"')
    source_names = [item[0] for item in rows.description]
    copied = 0
    batch: list[tuple[Any, ...]] = []
    for raw in rows:
        old = dict(zip(source_names, raw))
        values: list[Any] = []
        for name in insert_columns:
            if name in source_columns:
                values.append(old[name])
            elif db_name == "configdb" and table == "ENTITY_TYPES" and name == "HANDLE":
                values.append(handles[old["ID"]])
            elif db_name == "configdb" and table in {"FLOW", "IDP"} and name == "OU_ID":
                values.append(ou_id)
            elif db_name == "configdb" and table == "ROLE_ASSIGNMENT" and name == "ASSIGNMENT_OU_ID":
                values.append(assignment_ous[(old["ASSIGNEE_TYPE"], old["ASSIGNEE_ID"])])
            elif db_name == "configdb" and table == "ROLE_ASSIGNMENT" and name == "SHARING_POLICY_ID":
                values.append("")
            else:
                info = new_cols[name]
                not_null = bool(info[3])
                default = info[4]
                if not_null and default is None:
                    fail(f"{db_name}.{table}.{name} needs an explicit migration mapping")
                if default is not None:
                    # All new schema defaults used by this migration are SQL literals.
                    value = default
                    if isinstance(value, str) and len(value) >= 2 and value[0] == value[-1] == "'":
                        value = value[1:-1].replace("''", "'")
                    elif value == "NULL":
                        value = None
                    elif value in {"0", "1"}:
                        value = int(value)
                    values.append(value)
                else:
                    values.append(None)
        batch.append(tuple(values))
        if len(batch) >= 500:
            target.executemany(sql, batch)
            copied += len(batch)
            batch.clear()
    if batch:
        target.executemany(sql, batch)
        copied += len(batch)
    return copied


def migrate_sessions(
    source: sqlite3.Connection, target: sqlite3.Connection
) -> tuple[int, int]:
    legacy = set(tables(source))
    if "SESSION" in legacy or "SESSION_PARTICIPANT" in legacy:
        fail("Source Runtime Persistent DB already has unified SESSION tables; refusing v1.0.1 migration.")
    if "SSO_SESSION" not in legacy or "SSO_SESSION_PARTICIPANT" not in legacy:
        fail("Source Runtime Persistent DB is missing v1.0.1 SSO session tables.")
    missing_tfid = source.execute(
        "SELECT COUNT(*) FROM SSO_SESSION_PARTICIPANT WHERE TFID IS NULL OR TFID = ''"
    ).fetchone()[0]
    if missing_tfid:
        fail(
            f"{missing_tfid} SSO_SESSION_PARTICIPANT rows have no TFID; "
            "the v2 NOT NULL participant contract needs an explicit resolution."
        )
    target.executemany(
        """
        INSERT INTO SESSION (
            SESSION_ID, DEPLOYMENT_ID, TYPE, SUBJECT_ID, FLOW_ID, FLOW_VERSION,
            FLOW_EXECUTION_ID, ORIGIN_SESSION_ID, HANDLE_ID, AUTHENTICATED_AT,
            CREATED_AT, LAST_ACTIVE_AT, IDLE_EXPIRES_AT, ABSOLUTE_EXPIRES_AT,
            PROPERTIES, STATE, VERSION, UPDATED_AT
        ) VALUES (?, ?, 'SSO', ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?)
        """,
        (
            (
                row["SESSION_ID"], row["DEPLOYMENT_ID"], row["SUBJECT_ID"], row["FLOW_ID"],
                row["FLOW_VERSION"], row["FLOW_EXECUTION_ID"], row["HANDLE_ID"],
                row["AUTHENTICATED_AT"], row["CREATED_AT"], row["LAST_ACTIVE_AT"],
                row["IDLE_EXPIRES_AT"] or "0001-01-01 00:00:00",
                row["ABSOLUTE_EXPIRES_AT"] or "0001-01-01 00:00:00",
                row["STATE"], row["VERSION"], row["UPDATED_AT"],
            )
            for row in source.execute('SELECT * FROM "SSO_SESSION"')
        ),
    )
    target.executemany(
        """
        INSERT INTO SESSION_PARTICIPANT (
            SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID, TFID, FIRST_JOINED_AT, LAST_ACTIVE_AT
        ) VALUES (?, ?, ?, '', ?, ?, ?)
        """,
        source.execute('SELECT SESSION_ID, DEPLOYMENT_ID, APP_ID, TFID, FIRST_JOINED_AT, LAST_ACTIVE_AT FROM "SSO_SESSION_PARTICIPANT"'),
    )
    return (
        row_count(source, "SSO_SESSION"),
        row_count(source, "SSO_SESSION_PARTICIPANT"),
    )


def migrate_entity_runtime_data(
    old_entity: sqlite3.Connection, new_runtime: sqlite3.Connection
) -> int:
    new_runtime.executemany(
        """
        INSERT INTO ENTITY_RUNTIME_DATA (
            DEPLOYMENT_ID, ENTITY_ID, STATE, RUNTIME_ATTRIBUTES, REVISION, CREATED_AT, UPDATED_AT
        ) VALUES (?, ?, ?, '{}', 0, ?, ?)
        """,
        old_entity.execute(
            'SELECT DEPLOYMENT_ID, ID, STATE, CREATED_AT, UPDATED_AT FROM "ENTITY"'
        ),
    )
    return row_count(new_runtime, "ENTITY_RUNTIME_DATA")


def migrate(args: argparse.Namespace) -> dict[str, Any]:
    output = Path(args.output_dir).resolve()
    if output.exists() and any(output.iterdir()):
        fail(f"Output directory must be new or empty: {output}")
    output.mkdir(parents=True, exist_ok=True, mode=0o700)
    os.chmod(output, 0o700)
    schema_dir = Path(args.schema_dir).resolve()
    source_paths = {
        "configdb": Path(args.configdb).resolve(),
        "entitydb": Path(args.entitydb).resolve(),
        "runtime_persistent": Path(args.runtime_persistent).resolve(),
        "runtime_transient": Path(args.runtime_transient).resolve(),
    }

    with tempfile.TemporaryDirectory(prefix="thunderid-v101-migration-") as temp:
        snapshots = {name: Path(temp) / f"{name}.db" for name in DB_NAMES}
        for name in DB_NAMES:
            online_backup(source_paths[name], snapshots[name])

        old = {name: sqlite3.connect(snapshots[name]) for name in DB_NAMES}
        for db in old.values():
            db.row_factory = sqlite3.Row
        dp_dir = output / "dp"
        cp_dir = output / "cp"
        dp_dir.mkdir(mode=0o700)
        cp_dir.mkdir(mode=0o700)
        dp_paths = {name: dp_dir / f"{name}.db" for name in DB_NAMES}
        cp_paths = {name: cp_dir / f"{name}.db" for name in ("configdb", "entitydb", "runtime_persistent")}
        new = {name: sqlite3.connect(dp_paths[name]) for name in DB_NAMES}
        try:
            ou_id = default_ou_id(old["entitydb"], args.default_ou_id)
            handles = entity_type_handles(old["configdb"])
            assignment_ous = assignment_ou_map(old["configdb"], old["entitydb"])

            for name in DB_NAMES:
                schema_file = schema_dir / name / "sqlite.sql"
                if not schema_file.is_file():
                    fail(f"Missing v2 schema file: {schema_file}")
                new[name].executescript(schema_file.read_text(encoding="utf-8"))

            counts: dict[str, Any] = {}
            for name in ("entitydb", "configdb"):
                counts[name] = {}
                for table in tables(old[name]):
                    copied = copy_table(
                        old[name], new[name], name, table, ou_id, handles, assignment_ous
                    )
                    counts[name][table] = copied

            counts["runtime_persistent"] = {}
            for table in tables(old["runtime_persistent"]):
                if table in {"SSO_SESSION", "SSO_SESSION_PARTICIPANT"}:
                    continue
                if table not in tables(new["runtime_persistent"]):
                    fail(f"Runtime Persistent table {table} is absent from v2 schema")
                counts["runtime_persistent"][table] = copy_table(
                    old["runtime_persistent"], new["runtime_persistent"],
                    "runtime_persistent", table, ou_id, handles, assignment_ous
                )
            sessions, participants = migrate_sessions(
                old["runtime_persistent"], new["runtime_persistent"]
            )
            counts["runtime_persistent"]["SESSION"] = sessions
            counts["runtime_persistent"]["SESSION_PARTICIPANT"] = participants
            counts["runtime_persistent"]["ENTITY_RUNTIME_DATA"] = migrate_entity_runtime_data(
                old["entitydb"], new["runtime_persistent"]
            )

            counts["runtime_transient"] = {}
            for table in tables(old["runtime_transient"]):
                counts["runtime_transient"][table] = copy_table(
                    old["runtime_transient"], new["runtime_transient"],
                    "runtime_transient", table, ou_id, handles, assignment_ous
                )

            for name, db in new.items():
                db.commit()
                quick = db.execute("PRAGMA quick_check").fetchone()[0]
                if quick != "ok":
                    fail(f"{name} target quick_check failed: {quick}")
                fk = db.execute("PRAGMA foreign_key_check").fetchall()
                if fk:
                    fail(f"{name} target foreign_key_check failed with {len(fk)} row(s)")
            if row_count(new["entitydb"], "ENTITY") != row_count(old["entitydb"], "ENTITY"):
                fail("ENTITY row count changed")
            if row_count(new["runtime_persistent"], "ENTITY_RUNTIME_DATA") != row_count(old["entitydb"], "ENTITY"):
                fail("ENTITY_RUNTIME_DATA does not cover every source entity")
            if row_count(new["runtime_persistent"], "SESSION") != row_count(old["runtime_persistent"], "SSO_SESSION"):
                fail("SSO session migration row count mismatch")
            if row_count(new["runtime_persistent"], "SESSION_PARTICIPANT") != row_count(old["runtime_persistent"], "SSO_SESSION_PARTICIPANT"):
                fail("SSO session participant migration row count mismatch")

            # CP and DP must start with the same identity/configuration records so a user
            # authenticated by DP can be resolved by native CP user/group/role services.
            # Sessions and transient runtime remain DP-only; CP needs native entity account state.
            cp_counts: dict[str, Any] = {}
            for name in ("configdb", "entitydb"):
                online_backup(dp_paths[name], cp_paths[name])
                cp_db = sqlite3.connect(cp_paths[name])
                try:
                    quick = cp_db.execute("PRAGMA quick_check").fetchone()[0]
                    if quick != "ok":
                        fail(f"CP {name} seed quick_check failed: {quick}")
                    if tables(cp_db) != tables(new[name]):
                        fail(f"CP {name} seed table set differs from DP")
                    cp_counts[name] = {table: row_count(cp_db, table) for table in tables(cp_db)}
                    for table in tables(cp_db):
                        if row_count(cp_db, table) != row_count(new[name], table):
                            fail(f"CP {name}.{table} row count differs from DP seed")
                finally:
                    cp_db.close()

            # Native CP user resolution reads ENTITY_RUNTIME_DATA during bootstrap.
            # Initialize its own runtime schema; never clone DP session/revocation state.
            with closing(sqlite3.connect(cp_paths["runtime_persistent"])) as cp_runtime:
                cp_runtime.executescript((schema_dir / "runtime_persistent" / "sqlite.sql").read_text(encoding="utf-8"))
                migrate_entity_runtime_data(old["entitydb"], cp_runtime)
                cp_runtime.commit()
                if cp_runtime.execute("PRAGMA quick_check").fetchone()[0] != "ok":
                    fail("CP runtime_persistent quick_check failed")
                if cp_runtime.execute("PRAGMA foreign_key_check").fetchall():
                    fail("CP runtime_persistent foreign_key_check failed")
                ordered_state = 'SELECT * FROM ENTITY_RUNTIME_DATA ORDER BY DEPLOYMENT_ID, ENTITY_ID'
                if cp_runtime.execute(ordered_state).fetchall() != new["runtime_persistent"].execute(ordered_state).fetchall():
                    fail("CP entity runtime state differs from DP migrated state")
                cp_counts["runtime_persistent"] = {table: row_count(cp_runtime, table) for table in tables(cp_runtime)}
                if any(count != 0 for table, count in cp_counts["runtime_persistent"].items() if table != "ENTITY_RUNTIME_DATA"):
                    fail("CP runtime seed contains non-entity runtime records")
            for path in dp_paths.values():
                os.chmod(path, 0o600)
            for path in cp_paths.values():
                os.chmod(path, 0o600)

            report = {
                "migration": "v1.0.1-single-plane-sqlite-to-v2-cpdp",
                "status": "PASS",
                "source": {name: {"path": str(path), "sha256": sha256(path)} for name, path in source_paths.items()},
                "output": {
                    "dp": {name: {"path": str(path), "sha256": sha256(path)} for name, path in dp_paths.items()},
                    "cp": {name: {"path": str(path), "sha256": sha256(path)} for name, path in cp_paths.items()},
                },
                "default_ou_id": ou_id,
                "entity_type_handles": handles,
                "counts": {"dp": counts, "cp_seed": cp_counts},
                "notes": [
                    "Source DBs were opened read-only and snapshotted with SQLite online backup API.",
                    "Config and Entity DBs are copied to both CP and DP so authenticated DP subjects, groups and roles resolve on CP.",
                    "CP has a fresh runtime_persistent schema containing only migrated entity account state; sessions and transient runtime remain DP-only.",
                    "CP setup/bootstrap must add the CP gateway/version resources after the identity/config seed is restored.",
                    "All old entity STATE values are preserved in DP and CP runtime_persistent.ENTITY_RUNTIME_DATA.",
                    "All v1.0.1 SSO sessions are converted to DP SESSION records.",
            "Legacy SSO_SESSION_PARTICIPANT has no per-participant OU column; migrated OU_ID stays empty rather than inferring or widening an organization scope.",
                    "This migration does not deploy services, alter Helm, or change OAuth/authorization policy.",
                ],
            }
            report_path = output / "migration-report.json"
            report_path.write_text(json.dumps(report, indent=2, sort_keys=True) + "\n", encoding="utf-8")
            os.chmod(report_path, 0o600)
            return report
        finally:
            for db in (*old.values(), *new.values()):
                db.close()


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--configdb", required=True)
    parser.add_argument("--entitydb", required=True)
    parser.add_argument("--runtime-persistent", required=True)
    parser.add_argument("--runtime-transient", required=True)
    parser.add_argument("--output-dir", required=True)
    parser.add_argument("--schema-dir", default=str(Path(__file__).resolve().parent.parent / "dbscripts"))
    parser.add_argument("--default-ou-id")
    return parser.parse_args()


if __name__ == "__main__":
    try:
        result = migrate(parse_args())
        print(json.dumps({
            "status": result["status"],
            "output": result["output"],
            "counts": result["counts"],
            "report": str(Path(result["output"]["dp"]["configdb"]["path"]).parent.parent / "migration-report.json"),
        }, indent=2, sort_keys=True))
    except Exception as exc:
        print(f"Migration preflight failed: {exc}", file=sys.stderr)
        sys.exit(1)
