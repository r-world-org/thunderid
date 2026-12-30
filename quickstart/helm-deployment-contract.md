---
title: Helm Deployment Contract for the v2 Quickstart Pair
docType: reference
description: Deployment and migration requirements for the combined ThunderID Quickstart image.
---

# Helm Deployment Contract for the v2 Quickstart Pair

The official Quickstart release image contains both planes in **one container and one Pod**. This is intentional: the Control Plane reaches the Data Plane at `localhost`, both planes share the Quickstart TLS trust relationship, and `setup.sh` initializes them as one coordinated unit. Do not split CP and DP into separate Deployments unless the upstream Quickstart package is explicitly redesigned for cross-Pod DNS, TLS and bootstrap.

## Workload topology

- One Kubernetes Deployment runs the immutable combined Quickstart image.
- The image entrypoint is overridden to `./start.sh` after setup; `start.sh` launches both `dp/start.sh` and `cp/start-cp.sh` in the same container.
- A one-time Kubernetes setup Job runs `./setup.sh` with the same persistent mounts and the same `QUICKSTART_SETUP_MARKER` path. The main Deployment starts only after the Job succeeds.
- The Pod exposes two named ports: DP 8090 and CP 8095. Publish them through separate Services so routing and policy remain plane-specific.
- The existing PLN-87 Envoy sidecar remains in this same Pod and retains its 8443 port, ConfigMap, server TLS Secret, client-CA ConfigMap and Service.

## Persistence and adoption

The combined pack uses these paths:

| Plane | Data | Container path |
|---|---|---|
| DP | Config DB | `/opt/thunderid-quickstart/dp/database/configdb.db` |
| DP | Entity DB | `/opt/thunderid-quickstart/dp/database/entitydb.db` |
| DP | Runtime Persistent | `/opt/thunderid-quickstart/dp/database/runtime_persistent.db` |
| DP | Runtime Transient | `/opt/thunderid-quickstart/dp/database/runtime_transient.db` |
| DP | TLS/signing/encryption material | `/opt/thunderid-quickstart/dp/config/certs` |
| DP | Direct-auth secrets | `/opt/thunderid-quickstart/dp/config/secrets` |
| CP | Config DB | `/opt/thunderid-quickstart/cp/database/configdb.db` |
| CP | Entity DB | `/opt/thunderid-quickstart/cp/database/entitydb.db` |
| CP | TLS/signing/encryption material | `/opt/thunderid-quickstart/cp/config/certs` |

For production adoption, mount the existing DP database, certificate and secret PVCs at their corresponding DP paths. Add a separate CP database PVC and CP certificate PVC. The migration utility in PR #29 must pre-populate DP and CP DB claims before the setup Job runs. Do not initialize CP from a fresh default DB when migrating an existing identity store.

The Quickstart setup marker must live on persistent storage. The recommended marker is `/opt/thunderid-quickstart/dp/database/.quickstart-setup-done`, passed through `QUICKSTART_SETUP_MARKER` to both the setup Job and main Deployment. The setup Job must not run again on ordinary pod restarts or image rollouts.

## Deployment configuration and gateway key

- Mount DP and CP `deployment.yaml` from a ConfigMap built from the Quickstart package's deployment templates.
- Set the DP public URL to the existing production issuer origin; set CP's trusted issuer/JWKS to that exact DP origin. The CP native MCP resource audience is the CP public origin plus /mcp; the CP trusted-issuer audience remains the CP public origin for REST requests.
- Generate the CP-to-DP management key in ESO or another Secret Manager. Inject it only into the setup Job as `QUICKSTART_GATEWAY_KEY`.
- Render its SHA-256 digest into DP `deployment.yaml` as `server.security.management_api_key_hash`.
- Set `QUICKSTART_GATEWAY_KEY_HASH` and `QUICKSTART_CONFIG_READONLY=true`; bootstrap verifies the Secret/hash pair and never rewrites a read-only ConfigMap.
- Never place the plaintext key in Helm values, ConfigMaps, Git, logs or command-line arguments.

## Services and routing

- Keep the existing DP Service name and port 8090 so current OAuth, JWKS and DP routes do not move.
- Add a separate CP ClusterIP Service on 8095 for the native management APIs and MCP.
- Preserve the existing PLN-87 Envoy sidecar and the `thunder-pln87-private-tls` Service on 8443 without changing its selectors or mount names.
- Preserve the existing PLN-87 Owner MCP route at /mac-owner/mcp to r-pln87-central-pep. That route is a separate Mac Owner PEP/native-provider flow, not <ProductName />'s native CP MCP endpoint.
- Create a separate private <ProductName /> CP management-MCP route targeting CP 8095, with the exact existing Owner subject/client, issuer, audience and read-only UserView/RoleView/GroupView permissions. Validate it in isolation before any client adoption.
- Never repoint or replace the existing PLN-87 Owner PEP route as part of <ProductName /> CP adoption.
- Existing DP and PLN-87 routes must remain unchanged.

## Rollout and rollback

Before production adoption, render the chart using the exact existing release values and compare the rendered Deployment, Services, PVCs, ConfigMaps, Secrets and sidecar mounts. Require server-side dry-run, immutable image/chart digests, SQLite backup/restore, isolated CP/DP regression and an exact rollback rehearsal to the current image, Helm revision and original PVCs.
