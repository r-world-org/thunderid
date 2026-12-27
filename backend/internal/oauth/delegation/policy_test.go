// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"context"
	"slices"
	"testing"

	"github.com/thunder-id/thunderid/internal/system/config"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func fixture() (Policy, *providers.OAuthClient, *providers.ResourceServer) {
	p := Policy{config.DelegatedApplicationPolicy{
		Enabled: true, Generation: "fixture-v1", ApplicationID: "app-fixture",
		ClientID: "client-fixture", SubjectID: "user-fixture", OrganizationUnitID: "ou-fixture",
		ResourceServerID: "resource-fixture", ResourceIdentifier: "https://example.test/mcp",
		Permissions: []string{"github-mcp-read", "plane-mcp-read", "kubernetes-mcp-read", "grafana-mcp-read"},
	}}
	app := &providers.OAuthClient{
		ID: p.ApplicationID, ClientID: p.ClientID, OUID: p.OrganizationUnitID,
		EntityCategory: providers.EntityCategoryApp, PKCERequired: true,
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
		GrantTypes: []providers.GrantType{
			providers.GrantTypeAuthorizationCode,
			providers.GrantTypeRefreshToken,
		},
	}
	rs := &providers.ResourceServer{ID: p.ResourceServerID, Identifier: p.ResourceIdentifier,
		OUID: p.OrganizationUnitID}
	return p, app, rs
}

type roleProvider struct {
	providers.AuthorizationProvider
	t    *testing.T
	p    Policy
	held []string
	fail bool
}

func (f roleProvider) EvaluateAccessBatch(_ context.Context,
	req providers.AccessEvaluationsRequest) (*providers.AccessEvaluationsResponse, *tidcommon.ServiceError) {
	f.t.Helper()
	if f.fail {
		return nil, &tidcommon.ServiceError{}
	}
	resp := &providers.AccessEvaluationsResponse{}
	for _, e := range req.Evaluations {
		if e.Subject.ID != f.p.ApplicationID || e.Subject.Category != providers.EntityCategoryApp.String() ||
			len(e.Subject.GroupIDs) != 0 || len(e.Subject.RoleIDs) != 0 ||
			e.ResourceServer.ID != f.p.ResourceServerID || e.OUID != f.p.OrganizationUnitID {
			f.t.Fatal("evaluation did not use exact application role context")
		}
		resp.Evaluations = append(resp.Evaluations, providers.AccessEvaluationResponse{
			Decision:       slices.Contains(f.held, e.Permission.Name),
			GrantedInstead: []string{"owner-write"},
		})
	}
	return resp, nil
}

func TestGrantBindingAndRole(t *testing.T) {
	p, app, rs := fixture()
	binding := p.Fingerprint()
	if binding == "" {
		t.Fatal("valid policy missing fingerprint")
	}
	role := roleProvider{t: t, p: p, held: p.Permissions}
	authorize := func(policy Policy, client *providers.OAuthClient, resource *providers.ResourceServer,
		subject, category, marker string, scopes []string, provider providers.AuthorizationProvider) bool {
		return policy.AuthorizeGrant(context.Background(), provider, client, resource, subject,
			category, marker, scopes)
	}
	userCategory := providers.EntityCategoryUser.String()
	if !authorize(p, app, rs, p.SubjectID, userCategory, binding, p.Permissions, role) {
		t.Fatal("exact four-scope delegated grant denied")
	}
	if !authorize(p, app, rs, p.SubjectID, userCategory, binding, p.Permissions[:1], role) {
		t.Fatal("narrow refresh denied")
	}
	for _, tc := range []struct {
		name                      string
		subject, category, marker string
		scopes                    []string
	}{
		{"wrong subject", "other-user", userCategory, binding, p.Permissions},
		{"wrong category", p.SubjectID, providers.EntityCategoryAgent.String(), binding, p.Permissions},
		{"missing binding", p.SubjectID, userCategory, "", p.Permissions},
		{"wrong marker", p.SubjectID, userCategory, "bad", p.Permissions},
		{"mixed write", p.SubjectID, userCategory, binding, []string{"github-mcp-read", "owner-write"}},
		{"empty scopes", p.SubjectID, userCategory, binding, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if authorize(p, app, rs, tc.subject, tc.category, tc.marker, tc.scopes, role) {
				t.Fatal("unexpected delegated permission")
			}
		})
	}
	role.held = p.Permissions[:3]
	if authorize(p, app, rs, p.SubjectID, userCategory, binding, p.Permissions, role) {
		t.Fatal("removed application permission was reissued")
	}
	role.fail = true
	if authorize(p, app, rs, p.SubjectID, userCategory, binding, p.Permissions, role) {
		t.Fatal("provider failure granted permission")
	}
	if authorize(Policy{}, app, rs, p.SubjectID, userCategory, binding, p.Permissions, role) {
		t.Fatal("removed policy accepted old binding")
	}
	role.fail = false
	role.held = p.Permissions
	changed := p
	changed.Generation = "fixture-v2"
	if changed.Matches(binding) {
		t.Fatal("old authorization survived policy generation change")
	}
}

func TestClientResourceIsolation(t *testing.T) {
	p, app, rs := fixture()
	for _, change := range []func(*providers.OAuthClient){
		func(a *providers.OAuthClient) { a.ID = "other-app" },
		func(a *providers.OAuthClient) { a.ClientID = "other-client" },
		func(a *providers.OAuthClient) { a.OUID = "other-ou" },
		func(a *providers.OAuthClient) { a.PKCERequired = false },
		func(a *providers.OAuthClient) {
			a.GrantTypes = []providers.GrantType{providers.GrantTypeClientCredentials}
		},
		func(a *providers.OAuthClient) { a.ScopeClaims = map[string][]string{"github-mcp-read": {"sub"}} },
	} {
		copy := *app
		change(&copy)
		if p.ClientAllowed(&copy) {
			t.Fatal("unexpected client accepted")
		}
	}
	for _, change := range []func(*providers.ResourceServer){
		func(r *providers.ResourceServer) { r.ID = "other-resource" },
		func(r *providers.ResourceServer) { r.Identifier = "https://other.test/mcp" },
		func(r *providers.ResourceServer) { r.OUID = "other-ou" },
		func(r *providers.ResourceServer) { r.HierarchicalPermissions = true },
		func(r *providers.ResourceServer) { r.AuthorizationEngine.Type = "external" },
	} {
		copy := *rs
		change(&copy)
		if p.ResourceAllowed(&copy) {
			t.Fatal("unexpected resource accepted")
		}
	}
	policies := []config.DelegatedApplicationPolicy{p.DelegatedApplicationPolicy}
	if _, ok := find(policies, "other-app", "other-client"); ok {
		t.Fatal("unrelated client became managed")
	}
	if candidate, ok := find(policies, p.ApplicationID, "other-client"); !ok || candidate.ClientID == "other-client" {
		t.Fatal("partial match was not retained for refusal")
	}
	if candidate, ok := find(append(policies, policies[0]), p.ApplicationID, p.ClientID); !ok ||
		candidate.Fingerprint() != "" {
		t.Fatal("ambiguous policy fell back or was accepted")
	}
}
