#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
import argparse
import base64
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("provision", Path(__file__).with_name("provision-production-gateway-key.py"))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
KEY = b"A" * 64
NS = {"metadata": {"uid": "namespace-uid"}}
SECRET = {"metadata": {"name": m.NAME, "namespace": m.NAMESPACE, "uid": "secret-uid"},
          "type": "Opaque", "immutable": True, "data": {m.KEY: base64.b64encode(KEY).decode()}}


class GatewayKeyTest(unittest.TestCase):
    def args(self, mode):
        return argparse.Namespace(kubectl="kubectl", context="exact", namespace_uid="namespace-uid", mode=mode)

    def test_dry_run_does_not_create_or_disclose(self):
        with patch.object(m, "run", side_effect=[json.dumps(NS).encode(), b"", json.dumps(SECRET).encode()]) as run, patch.object(m.secrets, "token_urlsafe", return_value=KEY.decode()), contextlib.redirect_stdout(io.StringIO()) as out:
            m.main(self.args("dry-run"))
        self.assertEqual(run.call_count, 3)
        self.assertIn("--dry-run=server", run.call_args_list[-1].args[1])
        self.assertNotIn(KEY.decode(), out.getvalue())
        self.assertNotIn(base64.b64encode(KEY).decode(), out.getvalue())
        self.assertFalse(json.loads(out.getvalue())["production_mutated"])

    def test_create_only_once_and_verify_exact_value(self):
        with patch.object(m, "run", side_effect=[json.dumps(NS).encode(), b"", json.dumps(SECRET).encode(), b"secret/name", json.dumps(SECRET).encode()]) as run, patch.object(m.secrets, "token_urlsafe", return_value=KEY.decode()), contextlib.redirect_stdout(io.StringIO()) as out:
            m.main(self.args("create"))
        self.assertEqual(run.call_count, 5)
        self.assertEqual(run.call_args_list[3].args[1], ["create", "-f", "-", "-o", "name"])
        self.assertNotIn(KEY.decode(), out.getvalue())
        self.assertNotIn(base64.b64encode(KEY).decode(), out.getvalue())
        self.assertEqual(json.loads(out.getvalue())["secret_uid"], "secret-uid")

    def test_existing_secret_never_overwritten(self):
        with patch.object(m, "run", side_effect=[json.dumps(NS).encode(), json.dumps(SECRET).encode()]) as run:
            with self.assertRaisesRegex(RuntimeError, "exists"):
                m.main(self.args("create"))
        self.assertEqual(run.call_count, 2)

    def test_namespace_uid_mismatch_no_secret_access(self):
        with patch.object(m, "run", return_value=b'{"metadata":{"uid":"wrong"}}') as run:
            with self.assertRaisesRegex(RuntimeError, "UID mismatch"):
                m.main(self.args("create"))
        self.assertEqual(run.call_count, 1)

    def test_immutable_exact_key_only(self):
        for wrong in [dict(SECRET, immutable=False), dict(SECRET, data=dict(SECRET["data"], extra="YQ=="))]:
            with self.assertRaises(RuntimeError):
                m.validate(wrong)

    def test_verify_returns_hash_not_raw(self):
        with patch.object(m, "run", side_effect=[json.dumps(NS).encode(), json.dumps(SECRET).encode()]) as run, contextlib.redirect_stdout(io.StringIO()) as out:
            m.main(self.args("verify"))
        self.assertEqual(run.call_count, 2)
        self.assertEqual(json.loads(out.getvalue())["gateway_key_sha256"], m.hashlib.sha256(KEY).hexdigest())
        self.assertNotIn(KEY.decode(), out.getvalue())


if __name__ == "__main__":
    unittest.main()
