---
title: Migrating a v1.0.1 SQLite Deployment into the v2 Quickstart Data Plane
docType: guide
description: Migration boundaries, data mapping and validation requirements for moving a v1.0.1 SQLite deployment into the v2 Quickstart CP/DP architecture.
---

# Migrating a v1.0.1 SQLite Deployment into the v2 Quickstart Data Plane

> **Qualification status:** the database conversion utility is an isolated migration candidate. It is not a production deployment procedure and does not qualify the v1.0.1 Helm chart for v2.

## Architecture boundary

The v2 Quickstart is two deployments:

- **Data Plane (DP):** owns the runtime configuration and identity data, OAuth/OIDC, sessions, revocation state and runtime services. It is the Control Plane's default gateway.
- **Control Plane (CP):** owns projects, gateways and configuration versions. It has its own Config and Entity databases and no runtime databases. The CP console authors configuration on the DP gateway.

A v1.0.1 deployment's existing Config and Entity databases are migrated into **both CP and DP**. The same user, group, role and resource IDs must exist on both planes so a subject authenticated by DP can be resolved by native CP management tools. Runtime Persistent and Runtime Transient are migrated into **DP only**. CP-specific gateway/version resources are then added by the Quickstart CP bootstrap contract.

## Isolated conversion utility

`backend/scripts/upgrade_v101_sqlite_cpdp.py`:

- opens each source database read-only and takes a consistent SQLite online-backup snapshot;
- writes four new v2 DP databases and matching CP Config/Entity seed databases to a new output directory;
- never updates the source database files;
- requires exactly one source OU; multi-OU sources fail closed until a per-resource OU mapping is supplied;
- derives Entity Type handles from names and fails on collisions;
- assigns legacy flows and IDPs to the selected default OU;
- derives each Role Assignment's Assignment OU from the actual assignee Entity or Group;
- moves legacy Entity.STATE into Runtime Persistent ENTITY_RUNTIME_DATA;
- converts SSO_SESSION and SSO_SESSION_PARTICIPANT into SESSION and SESSION_PARTICIPANT;
- preserves each participant TFID; the v1.0.1 participant schema has no per-participant OU column, so the new OU_ID is left empty rather than guessed or widened;
- refuses participants with missing TFID and refuses enabled legacy trusted-issuer flags that have no explicit v2 mapping;
- runs SQLite quick_check and foreign_key_check on all outputs and writes a count/hash report.

Example (run only against isolated copies or approved online-backup source paths):

```bash
python3 backend/scripts/upgrade_v101_sqlite_cpdp.py \
  --configdb /secure/source/configdb.db \
  --entitydb /secure/source/entitydb.db \
  --runtime-persistent /secure/source/runtime_persistent.db \
  --runtime-transient /secure/source/runtime_transient.db \
  --output-dir /secure/isolated/migrated-dp
```

The output contains `dp/{configdb,entitydb,runtime_persistent,runtime_transient}.db` and `cp/{configdb,entitydb}.db`. It does not create certificates, the management API key, gateway registration, CP sign-in resources, Kubernetes Services, Helm values or ingress routes.

## Important deployment work still required

Before a real deployment, a supported chart/release integration must:

1. persist DP Config, Entity, Runtime Persistent and Runtime Transient at the paths used by the Quickstart package;
2. persist a separate CP Config and Entity database set;
3. persist CP signing/encryption keys separately while sharing only the intended DP TLS certificate;
4. run Quickstart initialization exactly once without re-running setup on every pod restart;
5. expose DP 8090 and CP 8095 while retaining the existing PLN-87 TLS sidecar and 8443 route;
6. provision and persist the DP-to-CP gateway management key without committing it to Git or logging it;
7. preserve the existing OAuth issuer and align the CP trusted-issuer audience with the registered Owner resource;
8. support a rollback to the exact previous image, Helm revision and original four database files.

Do not run the Quickstart `setup.sh` against a migrated production DP database as a substitute for this integration. Its bootstrap/import steps are intentionally for initializing the two-plane pack and may upsert resources or reset settings.

## Required acceptance

The migration is not accepted until an isolated clone proves:

- exact row-count preservation for every source table, with the documented SSO session table conversion and Entity state relocation;
- all IDs, credentials, resource servers, role assignments, group membership, inbound clients, flows, revocation records and runtime data remain semantically equivalent;
- Owner and Agent authentication, OAuth authorization-code/refresh flows, MCP authorization, role/group permission evaluation, revocation enforcement and session lifecycle pass end-to-end tests;
- a restore from the pre-migration SQLite online backups succeeds;
- the new CP can manage the DP gateway through the persisted management key;
- Helm render and server-side dry-run preserve the existing PLN-87 sidecar, mounts, Services, probes, RBAC and external routes.

No production adoption is implied by the existence of this utility.
