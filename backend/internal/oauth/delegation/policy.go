// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package delegation implements opt-in, issuer-owned OAuth application delegation.
// It does not grant roles: the existing resource-server authorization provider
// must authorize each requested permission for the configured application.
package delegation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Claim is the private, signed refresh-token policy binding. It is not an access-token permission.
const Claim = "thunder_delegation_policy"

// RuntimeKey is seeded by the validated OAuth authorization request, not by user input.
const RuntimeKey = "oauth_delegation_policy"

// Policy wraps the native server configuration for a single managed OAuth client.
type Policy struct {
	config.DelegatedApplicationPolicy
}

// Find returns a policy for either matching immutable application ID or OAuth client ID.
// A partial match or duplicate remains managed (and fails validation), never falls back.
func Find(appID, clientID string) (Policy, bool) {
	if !config.IsServerRuntimeInitialized() {
		return Policy{}, false
	}
	return find(config.GetServerRuntime().Config.OAuth.DelegatedApplications, appID, clientID)
}

func find(policies []config.DelegatedApplicationPolicy, appID, clientID string) (Policy, bool) {
	var found Policy
	matched := false
	for _, candidate := range policies {
		if (appID == "" || candidate.ApplicationID != appID) &&
			(clientID == "" || candidate.ClientID != clientID) {
			continue
		}
		if matched {
			return Policy{}, true
		}
		found = Policy{candidate}
		matched = true
	}
	return found, matched
}

// Fingerprint binds a grant to its complete policy and explicit generation.
// Empty denotes a malformed or disabled policy, and must never authorize a grant.
func (p Policy) Fingerprint() string {
	if !p.valid() {
		return ""
	}
	data, err := json.Marshal(p.DelegatedApplicationPolicy)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (p Policy) valid() bool {
	if !p.Enabled || len(p.Permissions) == 0 {
		return false
	}
	for _, value := range []string{p.Generation, p.ApplicationID, p.ClientID, p.SubjectID,
		p.OrganizationUnitID, p.ResourceServerID, p.ResourceIdentifier} {
		if !exact(value) {
			return false
		}
	}
	seen := make(map[string]bool, len(p.Permissions))
	for _, permission := range p.Permissions {
		if !exact(permission) || seen[permission] || slices.Contains([]string{
			"openid", "profile", "email", "phone", "address", "offline_access", "device_sso",
		}, permission) {
			return false
		}
		seen[permission] = true
	}
	return true
}

func exact(value string) bool {
	return value != "" && !strings.ContainsAny(value, " *\t\r\n")
}

// Matches checks the stored grant binding, including the case where a policy was
// removed after authorization. Existing non-managed grants have no binding.
func (p Policy) Matches(binding string) bool {
	return binding != "" && binding == p.Fingerprint()
}

// ClientAllowed restricts the feature to an ordinary public PKCE authorization-code
// application. Other grant types and custom OIDC scope aliases are not supported.
func (p Policy) ClientAllowed(app *providers.OAuthClient) bool {
	if p.Fingerprint() == "" || app == nil || app.ID != p.ApplicationID ||
		app.ClientID != p.ClientID || app.OUID != p.OrganizationUnitID ||
		app.EntityCategory != providers.EntityCategoryApp || !app.PKCERequired ||
		app.TokenEndpointAuthMethod != providers.TokenEndpointAuthMethodNone ||
		!slices.Contains(app.GrantTypes, providers.GrantTypeAuthorizationCode) {
		return false
	}
	for _, permission := range p.Permissions {
		if _, isOIDC := app.ScopeClaims[permission]; isOIDC {
			return false
		}
	}
	for _, grant := range app.GrantTypes {
		if grant != providers.GrantTypeAuthorizationCode && grant != providers.GrantTypeRefreshToken {
			return false
		}
	}
	return true
}

// SubjectAllowed accepts only the configured, authenticated local user entity.
func (p Policy) SubjectAllowed(id, category string) bool {
	return p.Fingerprint() != "" && id == p.SubjectID && category == providers.EntityCategoryUser.String()
}

// ResourceAllowed is deliberately restricted to non-hierarchical native RBAC;
// a wildcard, ancestor or external PDP must not widen the application's role.
func (p Policy) ResourceAllowed(rs *providers.ResourceServer) bool {
	return p.Fingerprint() != "" && rs != nil && rs.ID == p.ResourceServerID &&
		rs.Identifier == p.ResourceIdentifier && rs.OUID == p.OrganizationUnitID &&
		!rs.HierarchicalPermissions &&
		(rs.AuthorizationEngine.Type == "" || rs.AuthorizationEngine.Type == providers.AuthorizationEngineTypeRBAC)
}

// ScopesAllowed rejects any requested permission outside the exact ceiling.
func (p Policy) ScopesAllowed(scopes []string) bool {
	if p.Fingerprint() == "" || len(scopes) == 0 {
		return false
	}
	for _, scope := range scopes {
		if !slices.Contains(p.Permissions, scope) {
			return false
		}
	}
	return true
}

// Evaluate rechecks the exact application role against the actual resource on each
// issuance step, never using human groups, mapped roles, or granted alternatives.
func (p Policy) Evaluate(ctx context.Context, provider providers.AuthorizationProvider,
	rs *providers.ResourceServer, scopes []string) bool {
	if provider == nil || !p.ResourceAllowed(rs) || !p.ScopesAllowed(scopes) {
		return false
	}
	request := providers.AccessEvaluationsRequest{}
	for _, scope := range scopes {
		request.Evaluations = append(request.Evaluations, providers.AccessEvaluationRequest{
			Subject:        providers.Subject{ID: p.ApplicationID, Category: providers.EntityCategoryApp.String()},
			ResourceServer: providers.AccessEvaluationResourceServer{ID: rs.ID},
			Permission:     providers.Permission{Name: scope},
			OUID:           p.OrganizationUnitID,
		})
	}
	result, err := provider.EvaluateAccessBatch(ctx, request)
	if err != nil || result == nil || len(result.Evaluations) != len(scopes) {
		return false
	}
	for _, evaluation := range result.Evaluations {
		if !evaluation.Decision {
			return false
		}
	}
	return true
}

// AuthorizeGrant checks a previously issued grant against the current policy, client,
// authenticated subject, resource, and current application role. The caller must
// already have validated the authorization code or signed refresh token.
func (p Policy) AuthorizeGrant(ctx context.Context, provider providers.AuthorizationProvider,
	app *providers.OAuthClient, rs *providers.ResourceServer, subjectID, category, binding string,
	scopes []string) bool {
	return p.Matches(binding) && p.ClientAllowed(app) && p.SubjectAllowed(subjectID, category) &&
		p.Evaluate(ctx, provider, rs, scopes)
}
