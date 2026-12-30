# Explicit OAuth application delegation

This opt-in issuer policy allows a single authenticated local user to request exact
permissions held by one existing public PKCE application's role on one existing
non-hierarchical native RBAC resource server. It does not assign any role to the
user. All values below are synthetic examples, not production configuration.

```yaml
oauth:
  delegated_applications:
    - enabled: true
      generation: "unique-change-generation-v1"
      application_id: "existing-app-uuid"
      client_id: "existing-public-client-id"
      subject_id: "existing-local-user-uuid"
      organization_unit_id: "existing-ou-uuid"
      resource_server_id: "existing-resource-server-uuid"
      resource_identifier: "https://example.test/mcp"
      permissions:
        - github-mcp-read
        - plane-mcp-read
        - kubernetes-mcp-read
        - grafana-mcp-read
```

This is native issuer startup configuration, writable only by the server owner.
It is not an application self-service property. This maintenance backport targets v1.0.1, whose native RBAC engine evaluates the exact application ID and empty group list; its provider API does not expose the newer hierarchical or external PDP modes. The authenticated flow checks the local user category and the authorization code binds the signed assertion's user ID. The app and resource must belong
to the specified OU, the resource must use non-hierarchical native RBAC, the user
must be a local authenticated user with unmapped subject, and the app must be a
public S256 PKCE authorization-code client (optionally refresh token). OIDC
scopes, alternate grants and custom scope-to-claim aliases
of delegated permissions are refused. No policy means the normal existing
authorization path unless a previously issued grant carries a policy binding.

The authorize request is bound to a policy fingerprint. The authorization
executor checks the authenticated entity and current application role, not the
user's groups or any mapped grants. The signed assertion remains subject to
normal consent processing; the authorization code is bound to the same policy.
Code redemption and refresh re-evaluate application permissions under the
current policy and native resource server. The signed refresh token carries the
policy fingerprint, not a substitute for the RBAC decision. The existing
authorization code, PKCE, session and revocation checks still apply. A changed,
disabled or removed policy rejects previously bound requests/codes/refresh
tokens; permission deletion or native provider failure refuses issuance.

## Adoption and rollback

No policy is enabled by default. Use a fresh, never-reused generation when
reenabling or changing an approved grant. Keep a disabled entry when retiring
a managed client so new requests cannot fall back to normal user authorization.
Revoke the existing grant families and wait for outstanding access JWTs to expire
(or use the resource server's existing online revocation enforcement) before
removing the entry or downgrading the issuer. Already issued bearer access JWTs
can remain usable until expiry if the resource validates signatures offline.
A rollback to an older issuer that does not recognize the policy binding must
not be used while marked codes or refresh tokens are still live.

Before adopting any real policy, verify the application's exact current resource
role, native OU ownership, client ID/callback, user subject ID, PKCE and negative
scope results. Run actual signed-token positive and negative tests, revoked
refresh replay checks, and prove the intended resource only exposes the allowed
read tools. No production grant, role, app, gateway or endpoint change is included
in this source change.
