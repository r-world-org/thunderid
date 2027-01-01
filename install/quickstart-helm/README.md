# ThunderID Quickstart Helm chart

This chart deploys the **official combined Quickstart image**. The Data Plane and Control Plane run in one Pod and one container, as required by the current Quickstart package: the CP reaches the DP through localhost, and the setup process establishes their shared TLS and management-key relationship.

The chart exposes separate Services for DP (8090) and CP (8095). Native DP HTTPS is the default. For an existing HTTP Service contract, `planes.dp.service.portName` and `planes.dp.service.targetPort` may preserve the old port name and select exactly one named TCP port on an independently qualified existing same-Pod sidecar. This does not change DP native HTTPS or the CP-to-DP localhost TLS path. Before adopting an adapter, verify its upstream certificate validation, network policy, OAuth/issuer and rollback behavior; never expose a new unrestricted route or disable certificate verification. It also supports additional sidecars, volumes, mounts and optional Services. The current PLN-87 Envoy sidecar remains in the same Pod; its existing 8443 Service stays externally managed by the platform/GitOps owner and is not recreated by this chart.

## Important architecture and safety constraints

- Pin image.digest to an immutable combined Quickstart image. The existing Gateway-only image is not supported by this chart.
- Keep replicaCount: 1. The package uses local SQLite databases and two co-located processes.
- Do not split DP and CP into separate Deployments or Pods.
- The setup Job runs as a pre-install/pre-upgrade hook. It receives QUICKSTART_SKIP_SETUP_IF_MARKED=true, so an existing persistent marker makes subsequent upgrade hooks exit without rerunning bootstrap.
- The persistent setup marker is stored on the DP database PVC. Reinstalling or upgrading the release against retained PVCs skips setup.
- DP and CP deployment files are rendered from the Quickstart configuration templates. The DP public URL must be the exact existing issuer origin; CP's trusted issuer must match it. CP uses the in-Pod DP JWKS URL at https://localhost:8090/oauth2/jwks. The CP native MCP resource audience is explicitly set to the CP public URL plus /mcp.
- The DP-to-CP management key is read from an existing Secret. Only its SHA-256 digest is rendered into the DP ConfigMap. Do not put plaintext credentials in values files.
- Gateway key rotation is a separate operation: updating the Secret and hash alone is not sufficient because the matching key is also persisted in the CP gateway record.
- Existing production data must be migrated and restored into the target DP/CP database PVCs before installing this chart. Set persistence.requirePrepopulated=true for adoption; an empty DB claim then fails closed instead of being seeded with default Quickstart data. Fresh non-production installs may leave it false to seed empty claims from the image.

## Browser sign-in

The init container renders a browser-only `runtime_gateway_alias` from the exact Quickstart `https://localhost:8090` gateway to `planes.dp.publicUrl`. The browser resolver only accepts this alias when its HTTPS public origin matches the configured ThunderID trusted issuer. It never changes the persisted gateway registration, management key, certificate or same-Pod transport. An aliased runtime does not advertise an unqualified MCP or health endpoint; the existing deployment may expose those separately. The alias does not create routes or grant access to data-plane APIs: validate authenticated browser requests and the existing edge path policy independently before adoption.

The init container renders the packaged CP console issuer, Gate URL and CSP
`connect-src` from `planes.dp.publicUrl` at each Pod start. Only those two
browser files are mounted read-only from a Pod-local volume. The server's
in-Pod JWKS address stays on localhost. Unexpected package layouts fail closed.

Before rollout, verify the DP permits the exact CP browser origin for CORS,
the CP resource identifier matches `planes.cp.publicUrl`, and the existing
`CP_CONSOLE` client has that origin plus `/console` for both redirects.
Inspect any overriding CSP policy too. An existing setup marker skips bootstrap:
this change never rewrites stored clients or policies. Stop on a mismatch.
Verify the served console config, authorize and token destinations, callback
and authenticated API response before accepting the rollout.

### Public console origin and retained installations

The DP adds exactly `planes.cp.publicUrl` through its read-only CORS layer.
The existing writable layer, CP trust policy, private JWKS URL and client
redirects are not replaced. On first setup the chart uses the same origin
for the packaged Control Plane resource identifier. An unknown seed fails
closed. The local, non-Helm pack is unchanged.

A retained setup marker **does not migrate** a stored resource. Before rollout:

1. Check the DP's managed Control Plane resource ID `01900000-0000-7000-8000-000000000021`,
   the client redirect and logout URIs, and the full resources, actions and sharing
   policies against a protected export. Stop on drift, collision or missing evidence.
2. From the repository root, render the proposed resource offline (no network or credentials):

   ```sh
   CP_CONSOLE_URL=https://admin.example.test/console sh install/quickstart-helm/files/render-cp-resource.sh \
     backend/cmd/cpserver/idp-bootstrap/control-plane-resource-server.yaml
   ```

   Use the approved CP origin instead of the example. Compare the complete document
   against the original: only the identifier may differ. Retain the exact previous
   document for rollback. Never submit a partial tree: managed import prunes omitted
   children. Dry run alone does not prove child preservation.
3. Separately authorize any reconciliation through the existing managed import owner.
   Verify the same ID, unchanged permissions, correct audience and both callbacks.
   Do not replay setup, edit SQLite or widen the audience. Rolling the chart back
   removes the added CORS layer but does not undo an independently approved import.

## Optional REST authentication provider (PLN-69)

For a separately authorized DEV issuer, enable `configuration.authnProvider.rest`
with its base URL and credential types. Supply exactly one
`THUNDERID_WECHAT_PROVIDER_API_KEY` entry in the existing `extraEnv` list,
using a non-optional `valueFrom.secretKeyRef`. Do not put plaintext keys in
values or ConfigMaps. The provider is off by default, applies to the DP
runtime only, and the setup Job uses a separate DP config without the provider
or its API key. Existing CP configuration, delegated OAuth and migration
behavior are unchanged. This does not authorize rollout or identity registration.

## Migration boundary

Use the conversion candidate in [PR #29](https://github.com/r-world-org/thunderid/pull/29) to create:

- dp/{configdb,entitydb,runtime_persistent,runtime_transient}.db
- cp/{configdb,entitydb,runtime_persistent}.db

The same Config/Entity identity seed must exist on both planes; runtime DBs are DP-only. Restore these into new target PVCs and keep the original v1.0.1 PVCs untouched for rollback. The chart deliberately does not run a database migration automatically.

The CP persistent runtime seed uses the native schema and preserves entity account state only. DP-only SSO sessions, session participants, and transient runtime state are not copied to CP.

When `persistence.requirePrepopulated=true`, Quickstart uses the explicit migrated-bootstrap mode. It verifies all seven SQLite files before setup, retains existing default resources by exact native identity lookup, and uses native create/validation only for missing non-identity defaults. Existing Flow versions, applications, credentials, organization units, membership/role assignments, and global configuration/translation overlays are not replayed or reset. Missing foundational identities, ambiguous references, lookup errors, and an already-present CP sign-in or gateway fail closed. The native dependency guard is unchanged. The new CP sign-in and gateway are the standard Quickstart resources; review their permissions and verify existing Business/Personal OAuth before production adoption. New global configuration overlays (including CORS) must be explicitly reconciled without overwriting existing policy. An interrupted migration must be retried from a separate pristine migrated copy, not by resetting existing credentials or replaying setup against live storage.

For the current production release, the old thunder-database-pvc is the migration source, not the new Quickstart target DP database claim. Reuse of existing DP certificate and secret PVCs is supported through existingClaim.

## Required values

At minimum provide:

- image.digest: immutable digest of the combined Quickstart image.
- planes.dp.publicUrl and planes.cp.publicUrl: externally reachable HTTPS origins.
- gatewayKey.secretName, gatewayKey.secretKey, and the matching 64-character gatewayKey.sha256.
- admin.passwordSecret.name/key: existing Secret reference for the Quickstart admin account.
- Database/certificate PVC names or allow the chart to create retained PVCs.

See values-production-example.yaml for the current Thunder release naming and PLN-87 sidecar preservation wiring. It contains placeholders for release-specific origins, digests, and the gateway key hash.

### One-time gateway key custody

Use the existing authorized Secret-custody path for `thunder` and a single immutable Kubernetes Secret named `thunder-quickstart-gateway-key` with key `management-api-key`. ESO may be used where a controller already manages the target namespace. Installing its CRDs alone does not supply a controller. If the namespace has no ESO controller, do not broaden another namespace's controller or deploy a new one just to initialize the key.

The separately invoked [provision-production-gateway-key.py](provision-production-gateway-key.py) performs the native one-time Kubernetes Secret create using the already-authorized operator. It requires the exact cluster context and verified `thunder` namespace UID, refuses existing Secrets, performs server-side dry run and uses atomic create with `immutable: true`. The key is generated in process with 384 bits of randomness, passed only on stdin to kubectl, and never printed or placed in Helm values. The readback contains only the Secret name/UID and exact SHA-256 digest. On an ambiguous create outcome, inspect using `verify`; never repeat a create blindly. No Helm hook/controller owns or changes the Secret.

~~~bash
python3 install/quickstart-helm/provision-production-gateway-key.py \
  --context "$APPROVED_CONTEXT" --namespace-uid "$VERIFIED_THUNDER_NAMESPACE_UID" --mode dry-run
# Only after the normal source review/merge and Owner authorization:
python3 install/quickstart-helm/provision-production-gateway-key.py \
  --context "$APPROVED_CONTEXT" --namespace-uid "$VERIFIED_THUNDER_NAMESPACE_UID" --mode create
~~~

Bind `gatewayKey.secretName=thunder-quickstart-gateway-key`, `gatewayKey.secretKey=management-api-key`, and the verified hash to `gatewayKey.sha256`. Preserve this Secret across every ordinary upgrade and rollback; never delete or regenerate it to retry setup. Rotation requires a separate coordinated DP/CP gateway-record operation, not replacement of the live key.

This prerequisite does not authorize installation, route exposure, production database migration, or new role/scope grants. The separate private CP origin and route, delegated OAuth regression, retained PVC migration, and rollback qualification remain required.

## Install and inspect

~~~bash
helm lint ./install/quickstart-helm
helm template thunder ./install/quickstart-helm \
  --namespace thunder \
  -f ./install/quickstart-helm/values-production-example.yaml
~~~

Before a production rollout, render against the exact current release values and verify that the output retains:

- Deployment name thunder-deployment and labels selected by the existing services;
- DP Service thunder-service:8090;
- PLN-87 Envoy sidecar, its three volume mounts, and the existing externally managed thunder-pln87-private-tls:8443 Service selector/port;
- existing OpenChoreo Control application and Backstage OIDC declarative-resource Secret mounts on the DP application resources path;
- the existing DP database/certs/secrets PVCs or their approved migrated target claims;
- no unapproved changes to the DP issuer, Owner OAuth client, scopes, or current routes; the PLN-87 /mac-owner/mcp route remains separate and unchanged.

The chart does not itself perform the production migration, create the separate ThunderID CP management-MCP route, or deploy to the cluster. Preserve the existing PLN-87 /mac-owner/mcp route to r-pln87-central-pep; it is a separate Mac Owner PEP flow and must not be repointed to ThunderID CP.

### Existing delegated OAuth policy

For an existing deployment, retain the previously authorized issuer policy list under the same `configuration.oauth.delegatedApplications` Helm values key. The chart renders the list verbatim only in the Data Plane `oauth.delegated_applications` configuration. An empty list omits the policy, preserving default behavior. Preserve each application's identity, organization unit, resource and permission ceiling; do not put credentials into values. The Control Plane configuration is unchanged. Verify both Business and Personal authorization-code and refresh flows on a migrated copy before adoption; do not infer acceptance from chart rendering.
