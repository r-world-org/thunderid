#!/usr/bin/env python3
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

import importlib.util
import sqlite3
import tempfile
import unittest
from argparse import Namespace
from pathlib import Path

SCRIPT = Path(__file__).with_name("upgrade_v101_sqlite_cpdp.py")
SPEC = importlib.util.spec_from_file_location("upgrade_v101_sqlite_cpdp", SCRIPT)
MIGRATOR = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MIGRATOR)


def create_db(path: Path, statements: str) -> None:
    db = sqlite3.connect(path)
    try:
        db.executescript(statements)
        db.commit()
    finally:
        db.close()


class V101SQLiteMigrationTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.schema_dir = SCRIPT.parents[1] / "dbscripts"
        self.sources = {
            name: self.root / f"{name}-v101.db"
            for name in MIGRATOR.DB_NAMES
        }
        create_db(
            self.sources["entitydb"],
            """
            CREATE TABLE ORGANIZATION_UNIT (
                DEPLOYMENT_ID TEXT NOT NULL, OU_ID TEXT PRIMARY KEY, PARENT_ID TEXT,
                HANDLE TEXT NOT NULL, NAME TEXT NOT NULL, DESCRIPTION TEXT, METADATA TEXT,
                CREATED_AT TEXT NOT NULL, UPDATED_AT TEXT NOT NULL
            );
            CREATE TABLE ENTITY (
                DEPLOYMENT_ID TEXT NOT NULL, ID TEXT PRIMARY KEY, CATEGORY TEXT NOT NULL,
                TYPE TEXT NOT NULL, STATE TEXT NOT NULL, OU_ID TEXT NOT NULL, ATTRIBUTES TEXT,
                SYSTEM_ATTRIBUTES TEXT, CREDENTIALS TEXT, SYSTEM_CREDENTIALS TEXT,
                CREATED_AT TEXT NOT NULL, UPDATED_AT TEXT NOT NULL
            );
            CREATE TABLE "GROUP" (
                DEPLOYMENT_ID TEXT NOT NULL, ID TEXT PRIMARY KEY, OU_ID TEXT NOT NULL,
                NAME TEXT NOT NULL, DESCRIPTION TEXT, CREATED_AT TEXT NOT NULL, UPDATED_AT TEXT NOT NULL
            );
            INSERT INTO ORGANIZATION_UNIT VALUES ('d','ou-default',NULL,'default','Default',NULL,NULL,'t0','t0');
            INSERT INTO ENTITY VALUES ('d','user-1','user','Person','ACTIVE','ou-default','{}',NULL,NULL,NULL,'t0','t0');
            INSERT INTO ENTITY VALUES ('d','user-disabled','user','Person','DISABLED','ou-default','{}',NULL,NULL,NULL,'t0','t0');
            INSERT INTO "GROUP" VALUES ('d','group-1','ou-default','Administrators',NULL,'t0','t0');
            """,
        )
        create_db(
            self.sources["configdb"],
            """
            CREATE TABLE ENTITY_TYPES (
                DEPLOYMENT_ID TEXT NOT NULL, ID TEXT PRIMARY KEY, CATEGORY TEXT NOT NULL,
                NAME TEXT NOT NULL, OU_ID TEXT NOT NULL, ALLOW_SELF_REGISTRATION INTEGER NOT NULL DEFAULT 0,
                SCHEMA_DEF TEXT NOT NULL, SYSTEM_ATTRIBUTES TEXT, CREATED_AT TEXT, UPDATED_AT TEXT
            );
            CREATE TABLE FLOW (
                DEPLOYMENT_ID TEXT NOT NULL, ID TEXT PRIMARY KEY, HANDLE TEXT NOT NULL, NAME TEXT NOT NULL,
                FLOW_TYPE TEXT NOT NULL, ACTIVE_VERSION INTEGER NOT NULL, CREATED_AT TEXT, UPDATED_AT TEXT
            );
            CREATE TABLE ROLE_ASSIGNMENT (
                DEPLOYMENT_ID TEXT NOT NULL, ROLE_ID TEXT NOT NULL, ASSIGNEE_TYPE TEXT NOT NULL,
                ASSIGNEE_ID TEXT NOT NULL, CREATED_AT TEXT, UPDATED_AT TEXT,
                PRIMARY KEY (ROLE_ID, DEPLOYMENT_ID, ASSIGNEE_TYPE, ASSIGNEE_ID)
            );
            INSERT INTO ENTITY_TYPES VALUES ('d','type-user','user','Person','ou-default',0,'{}',NULL,'t0','t0');
            INSERT INTO FLOW VALUES ('d','flow-1','login','Login','AUTH',1,'t0','t0');
            INSERT INTO ROLE_ASSIGNMENT VALUES ('d','role-1','entity','user-1','t0','t0');
            INSERT INTO ROLE_ASSIGNMENT VALUES ('d','role-2','group','group-1','t0','t0');
            """,
        )
        create_db(
            self.sources["runtime_persistent"],
            """
            CREATE TABLE SSO_SESSION (
                SESSION_ID TEXT NOT NULL, DEPLOYMENT_ID TEXT NOT NULL, SUBJECT_ID TEXT NOT NULL,
                FLOW_ID TEXT NOT NULL, FLOW_VERSION INTEGER NOT NULL, FLOW_EXECUTION_ID TEXT NOT NULL,
                HANDLE_ID TEXT NOT NULL, AUTHENTICATED_AT TEXT NOT NULL, CREATED_AT TEXT NOT NULL,
                LAST_ACTIVE_AT TEXT NOT NULL, IDLE_EXPIRES_AT TEXT, ABSOLUTE_EXPIRES_AT TEXT,
                STATE TEXT NOT NULL, VERSION INTEGER NOT NULL, UPDATED_AT TEXT NOT NULL,
                PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID)
            );
            CREATE TABLE SSO_SESSION_PARTICIPANT (
                SESSION_ID TEXT NOT NULL, DEPLOYMENT_ID TEXT NOT NULL, APP_ID TEXT NOT NULL,
                TFID TEXT, FIRST_JOINED_AT TEXT NOT NULL, LAST_ACTIVE_AT TEXT NOT NULL,
                PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, APP_ID)
            );
            INSERT INTO SSO_SESSION VALUES ('s1','d','user-1','flow-1',1,'exec-1','handle-1','t0','t0','t0',NULL,NULL,'ACTIVE',1,'t0');
            INSERT INTO SSO_SESSION_PARTICIPANT VALUES ('s1','d','app-1','tf-1','t0','t0');
            """,
        )
        create_db(
            self.sources["runtime_transient"],
            """
            CREATE TABLE RUNTIME_STORE (
                DEPLOYMENT_ID TEXT NOT NULL, NAMESPACE TEXT NOT NULL, KEY TEXT NOT NULL,
                VALUE TEXT, CREATED_AT TEXT, UPDATED_AT TEXT,
                PRIMARY KEY (DEPLOYMENT_ID, NAMESPACE, KEY)
            );
            INSERT INTO RUNTIME_STORE VALUES ('d','test','key','value','t0','t0');
            """,
        )

    def tearDown(self) -> None:
        self.temp.cleanup()

    def test_migrates_data_plane_databases_without_mutating_sources(self) -> None:
        source_hashes = {name: MIGRATOR.sha256(path) for name, path in self.sources.items()}
        output = self.root / "migrated"
        args = Namespace(
            output_dir=str(output),
            schema_dir=str(self.schema_dir),
            configdb=str(self.sources["configdb"]),
            entitydb=str(self.sources["entitydb"]),
            runtime_persistent=str(self.sources["runtime_persistent"]),
            runtime_transient=str(self.sources["runtime_transient"]),
            default_ou_id=None,
        )
        report = MIGRATOR.migrate(args)
        self.assertEqual(report["status"], "PASS")
        self.assertEqual(source_hashes, {name: MIGRATOR.sha256(path) for name, path in self.sources.items()})

        entity = sqlite3.connect(output / "dp" / "entitydb.db")
        self.assertEqual(entity.execute('SELECT PROJECT_ID FROM ENTITY WHERE ID="user-1"').fetchone()[0], None)
        runtime = sqlite3.connect(output / "dp" / "runtime_persistent.db")
        self.assertEqual(
            runtime.execute('SELECT STATE FROM ENTITY_RUNTIME_DATA WHERE ENTITY_ID="user-1"').fetchone()[0],
            "ACTIVE",
        )
        self.assertEqual(runtime.execute("SELECT COUNT(*) FROM SESSION").fetchone()[0], 1)
        self.assertEqual(runtime.execute("SELECT COUNT(*) FROM SESSION_PARTICIPANT").fetchone()[0], 1)
        self.assertEqual(
            runtime.execute('SELECT OU_ID FROM SESSION_PARTICIPANT').fetchone()[0],
            "",
            "the v1.0.1 participant table has no OU column; migration must not invent one",
        )
        self.assertEqual(
            runtime.execute("SELECT IDLE_EXPIRES_AT FROM SESSION").fetchone()[0],
            "0001-01-01 00:00:00",
        )
        config = sqlite3.connect(output / "dp" / "configdb.db")
        self.assertEqual(config.execute('SELECT HANDLE FROM ENTITY_TYPES WHERE ID="type-user"').fetchone()[0], "person")
        self.assertEqual(config.execute('SELECT OU_ID FROM FLOW WHERE ID="flow-1"').fetchone()[0], "ou-default")
        self.assertEqual(
            config.execute('SELECT ASSIGNMENT_OU_ID FROM ROLE_ASSIGNMENT WHERE ASSIGNEE_ID="user-1"').fetchone()[0],
            "ou-default",
        )
        self.assertEqual(
            config.execute('SELECT ASSIGNMENT_OU_ID FROM ROLE_ASSIGNMENT WHERE ASSIGNEE_ID="group-1"').fetchone()[0],
            "ou-default",
        )
        cp_config = sqlite3.connect(output / "cp" / "configdb.db")
        cp_entity = sqlite3.connect(output / "cp" / "entitydb.db")
        self.assertEqual(cp_config.execute('SELECT COUNT(*) FROM ROLE_ASSIGNMENT').fetchone()[0], 2)
        self.assertEqual(cp_entity.execute('SELECT COUNT(*) FROM ENTITY').fetchone()[0], 2)
        self.assertEqual(
            cp_entity.execute('SELECT ID FROM ENTITY').fetchone()[0],
            entity.execute('SELECT ID FROM ENTITY').fetchone()[0],
        )
        self.assertEqual(set(report["output"]["cp"]), {"configdb", "entitydb", "runtime_persistent"})
        cp_runtime = sqlite3.connect(output / "cp" / "runtime_persistent.db")
        state = "SELECT ENTITY_ID, STATE FROM ENTITY_RUNTIME_DATA ORDER BY ENTITY_ID"
        self.assertEqual(cp_runtime.execute(state).fetchall(), runtime.execute(state).fetchall())
        self.assertEqual(cp_runtime.execute(state).fetchall(), [("user-1", "ACTIVE"), ("user-disabled", "DISABLED")])
        self.assertEqual(cp_runtime.execute("SELECT COUNT(*) FROM SESSION").fetchone()[0], 0)
        self.assertEqual(cp_runtime.execute("SELECT COUNT(*) FROM SESSION_PARTICIPANT").fetchone()[0], 0)
        self.assertTrue(all(count == 0 for table, count in report["counts"]["cp_seed"]["runtime_persistent"].items() if table != "ENTITY_RUNTIME_DATA"))
        self.assertFalse((output / "cp" / "runtime_transient.db").exists())
        cp_runtime.close()
        cp_config.close()
        cp_entity.close()

    def test_refuses_multiple_ous_even_when_default_is_selected(self) -> None:
        db = sqlite3.connect(self.sources["entitydb"])
        db.execute(
            "INSERT INTO ORGANIZATION_UNIT VALUES ('d','ou-second','ou-default','second','Second',NULL,NULL,'t0','t0')"
        )
        db.commit()
        db.close()
        args = Namespace(
            output_dir=str(self.root / "migrated-multi-ou"),
            schema_dir=str(self.schema_dir),
            configdb=str(self.sources["configdb"]),
            entitydb=str(self.sources["entitydb"]),
            runtime_persistent=str(self.sources["runtime_persistent"]),
            runtime_transient=str(self.sources["runtime_transient"]),
            default_ou_id="ou-default",
        )
        with self.assertRaisesRegex(RuntimeError, "exactly one source OU"):
            MIGRATOR.migrate(args)

    def test_refuses_missing_session_participant_tfid(self) -> None:
        db = sqlite3.connect(self.sources["runtime_persistent"])
        db.execute("UPDATE SSO_SESSION_PARTICIPANT SET TFID = NULL")
        db.commit()
        db.close()
        args = Namespace(
            output_dir=str(self.root / "migrated-bad"),
            schema_dir=str(self.schema_dir),
            configdb=str(self.sources["configdb"]),
            entitydb=str(self.sources["entitydb"]),
            runtime_persistent=str(self.sources["runtime_persistent"]),
            runtime_transient=str(self.sources["runtime_transient"]),
            default_ou_id=None,
        )
        with self.assertRaisesRegex(RuntimeError, "no TFID"):
            MIGRATOR.migrate(args)


if __name__ == "__main__":
    unittest.main()
