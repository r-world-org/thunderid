# Helm deployment contract for the v2 Quickstart CP/DP pair

This document defines the deployment shape enabled by the persistent setup marker and read-only gateway-key support. It is a design contract, not a chart or production deployment.

## Workload topology

Use the already-published combined Quickstart image by immutable digest, but run the planes as separate Kubernetes Deployments:

- A one-time setup Job mounts all DP and CP persistence/config volumes and runs `./setup.sh`. It must run only when both persistent setup markers are absent. It writes the DP marker under the DP database PVC and a CP marker under the CP database PVC after setup succeeds.
- The DP Deployment uses the same image with command `./dp/start.sh`, exposes 8090, and mounts only DP persistence.
- The CP Deployment uses the same image with command `./cp/start-cp.sh`, exposes 8095, and mounts only CP persistence.
- Both Deployments use the same image digest and the same initial Config/Entity database seed. Runtime Persistent and Runtime Transient databases are DP-only.

This avoids running both servers in one long-lived pod and allows independent probes, Services, resource limits and rollout control.

## Persistence

| Plane | Volume | Mount path |
|---|---|---|
| DP | Config DB | `/opt/thunderid-quickstart/dp/database/configdb.db` (directory mount) |
| DP | Entity DB | `/opt/thunderid-quickstart/dp/database/entitydb.db` |
| DP | Runtime Persistent | `/opt/thunderid-quickstart/dp/database/runtime_persistent.db` |
| DP | Runtime Transient | `/opt/thunderid-quickstart/dp/database/runtime_transient.db` |
| DP | TLS/signing certificates | `/opt/thunderid-quickstart/dp/config/certs` |
| DP | Direct-auth secrets | `/opt/thunderid-quickstart/dp/config/secrets` |
| CP | Config DB | `/opt/thunderid-quickstart/cp/database/configdb.db` |
| CP | Entity DB | `/opt/thunderid-quickstart/cp/database/entitydb.db` |
| CP | TLS/signing/encryption keys | `/opt/thunderid-quickstart/cp/config/certs` |

The setup Job must mount both DP and CP PVC sets. The DP TLS server certificate/key are copied to the CP certificate directory by the Quickstart setup contract; CP-specific signing/encryption material remains in the CP certificate PVC.

## Setup lifecycle

- Set `QUICKSTART_SETUP_MARKER` to a persistent marker on the DP DB PVC for the setup Job and DP start.
- Set the same variable to a marker on the CP DB PVC for CP start. The setup Job writes both markers only after both planes finish setup successfully.
- The setup Job checks both markers before running. If both exist, it exits without re-running setup.
- DP and CP Deployments run their respective start scripts and never run setup.
- On upgrade, setup must not be re-run against an existing database unless an explicit migration job is being executed.

## Gateway key and configuration

- The gateway management key is generated/stored by ESO or another Secret Manager and mounted only into the setup Job/CP bootstrap as a Secret reference.
- The matching SHA-256 hash is rendered into the DP deployment ConfigMap. The hash is not a credential, but must be derived from the same secret version.
- Set `QUICKSTART_CONFIG_READONLY=true`; setup verifies the mounted hash and fails on mismatch instead of rewriting a read-only ConfigMap.
- Never place the plaintext key in Helm values, ConfigMaps, Git, logs or command-line arguments.

## Services and sidecars

- Preserve the existing DP Service name/port 8090 and OAuth issuer route.
- Add a separate CP ClusterIP Service on 8095 for native management MCP and CP APIs.
- Preserve the existing PLN-87 TLS Envoy container, its config/server/client-CA mounts, its dedicated 8443 Service and current routes. The chart must support explicit `extraContainers`, `extraVolumes` and an additional Service selector/port, or render the existing sidecar natively.
- Do not remove or silently recreate the sidecar as part of the first CP/DP adoption.

## OAuth and Owner route

- DP remains the issuer and JWKS source at the existing `https://auth.rnow.online` origin.
- CP trusted issuer uses that issuer/JWKS and the exact existing Owner resource audience. Do not create a new OAuth client, widen scopes or change the Owner subject.
- The Mac Owner Agentgateway route must target CP 8095, while existing DP/OAuth and PLN-87 routes remain unchanged.
- Validate the exact signed Owner token against CP in isolation before switching the live Owner backend.

## Rollout and rollback

Before production adoption, render with the existing Helm release values and compare all resources. Require server-side dry-run, immutable image/chart digests, a verified SQLite online backup and restore, and a complete isolated CP/DP regression. Rollback must restore the exact previous image, Helm revision, original four DP SQLite DBs, existing CP/DP config, and PLN-87 sidecar/service state.
