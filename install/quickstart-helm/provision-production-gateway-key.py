#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""One-time native Secret custody for the existing thunder Quickstart release.

Only use after the ordinary source review/merge and Owner authorization.
No plaintext secret enters command arguments, stdout, Helm values, or files.
"""
import argparse
import base64
import hashlib
import json
import re
import secrets
import subprocess

NAME = "thunder-quickstart-gateway-key"
NAMESPACE = "thunder"
KEY = "management-api-key"


def run(kubectl, args, payload=None):
    try:
        result = subprocess.run([*kubectl, *args], input=payload,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                check=False, timeout=45)
    except (OSError, subprocess.TimeoutExpired):
        raise RuntimeError("Kubernetes request unavailable; inspect before retrying") from None
    if result.returncode:
        # API errors can contain request data. Never emit stdout or stderr.
        raise RuntimeError("Kubernetes request failed; inspect before retrying")
    return result.stdout


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def read_secret(k):
    raw = run(k, ["get", "secret", NAME, "--ignore-not-found", "-o", "json"])
    return json.loads(raw) if raw.strip() else None


def validate(obj, expected=None):
    metadata = obj["metadata"]
    require(metadata.get("name") == NAME and metadata.get("namespace") == NAMESPACE,
            "Unexpected Secret identity")
    require(obj.get("type") == "Opaque" and obj.get("immutable") is True
            and not metadata.get("ownerReferences") and set(obj["data"]) == {KEY},
            "Unexpected Secret type, ownership, mutability, or data keys")
    key = base64.b64decode(obj["data"][KEY], validate=True)
    require(re.fullmatch(rb"[A-Za-z0-9_-]{64}", key) is not None,
            "Unexpected gateway key shape")
    if expected is not None:
        require(secrets.compare_digest(key, expected), "Stored key differs from generated key")
    return {"secret_name": NAME, "secret_uid": metadata.get("uid"),
            "gateway_key_sha256": hashlib.sha256(key).hexdigest()}


def main(args):
    kubectl = [args.kubectl, "--context", args.context]
    actual = json.loads(run(kubectl, ["get", "namespace", NAMESPACE, "-o", "json"]))
    require(actual["metadata"]["uid"] == args.namespace_uid, "Namespace UID mismatch")
    k = [*kubectl, "-n", NAMESPACE]
    old = read_secret(k)
    if args.mode == "verify":
        require(old is not None, "Gateway key Secret not found")
        print(json.dumps(validate(old)))
        return
    require(old is None, "Gateway key exists; use verify, never overwrite or regenerate")
    key = secrets.token_urlsafe(48).encode("ascii")
    require(len(key) == 64, "Unexpected generated key length")
    manifest = {"apiVersion": "v1", "kind": "Secret",
                "metadata": {"name": NAME, "namespace": NAMESPACE},
                "type": "Opaque", "immutable": True,
                "data": {KEY: base64.b64encode(key).decode("ascii")}}
    raw = json.dumps(manifest).encode("utf-8")
    trial = json.loads(run(k, ["create", "--dry-run=server", "-f", "-", "-o", "json"], raw))
    validate(trial, key)
    if args.mode == "dry-run":
        print(json.dumps({"status": "SERVER_DRY_RUN_PASS", "secret_name": NAME,
                          "production_mutated": False}))
        return
    # Atomic create: a concurrent creation returns a conflict, never overwrites.
    run(k, ["create", "-f", "-", "-o", "name"], raw)
    readback = read_secret(k)
    require(readback is not None, "Created Secret not found; inspect before retrying")
    verified = validate(readback, key)
    require(bool(verified["secret_uid"]), "Missing persisted Secret UID")
    print(json.dumps(verified))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--kubectl", default="kubectl")
    p.add_argument("--context", required=True)
    p.add_argument("--namespace-uid", required=True)
    p.add_argument("--mode", choices=("verify", "dry-run", "create"), default="verify")
    try:
        main(p.parse_args())
    except Exception:
        # No exception details may contain credentials or request payloads.
        print("GATEWAY_KEY_OPERATION_STOPPED: verify exact namespace, Secret identity and prior operation; never regenerate.")
        raise SystemExit(1)
