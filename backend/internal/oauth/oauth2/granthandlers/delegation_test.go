// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/oauth/delegation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	roleauthzmock "github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

// The real redemption handler must refuse a marked authorization code after
// the issuer-owned policy has been removed. PKCE is still actually verified.
func TestRemovedDelegationPolicyRefusesCodeRedemption(t *testing.T) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	if err := config.InitializeServerRuntime("test", &config.Config{}); err != nil {
		t.Fatal(err)
	}
	service := authzmock.NewAuthorizeServiceInterfaceMock(t)
	app := &providers.OAuthClient{ID: "app-fixture", ClientID: "client-fixture"}
	code := &authz.AuthorizationCode{
		ClientID: app.ClientID, AuthorizedUserID: "user-fixture",
		CodeChallenge: testCodeChallenge, CodeChallengeMethod: "S256",
		DelegationPolicy: "removed-policy", ExpiryTime: time.Now().Add(time.Minute),
	}
	service.On("GetAuthorizationCodeDetails", mock.Anything, app.ClientID, "code-fixture").
		Return(code, nil).Once()
	handler := &authorizationCodeGrantHandler{authzService: service}
	req := &model.TokenRequest{ClientID: app.ClientID, Code: "code-fixture",
		GrantType:    string(providers.GrantTypeAuthorizationCode),
		CodeVerifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"}
	resp, err := handler.HandleGrant(context.Background(), req, app)
	if resp != nil || err == nil || err.Error != constants.ErrorInvalidGrant {
		t.Fatalf("expected invalid_grant, got response=%v error=%v", resp, err)
	}
}

func TestDelegatedRefreshScopes(t *testing.T) {
	p := delegation.Policy{DelegatedApplicationPolicy: config.DelegatedApplicationPolicy{
		Enabled: true, Generation: "fixture-v1", ApplicationID: "app-fixture",
		ClientID: "client-fixture", SubjectID: "user-fixture", OrganizationUnitID: "ou-fixture",
		ResourceServerID: "resource-fixture", ResourceIdentifier: "https://example.test/mcp",
		Permissions: []string{"read"},
	}}
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	if err := config.InitializeServerRuntime("test", &config.Config{
		OAuth: config.OAuthConfig{
			DelegatedApplications: []config.DelegatedApplicationPolicy{p.DelegatedApplicationPolicy},
		},
	}); err != nil {
		t.Fatal(err)
	}
	app := &providers.OAuthClient{
		ID: p.ApplicationID, ClientID: p.ClientID, OUID: p.OrganizationUnitID,
		EntityCategory: providers.EntityCategoryApp, PKCERequired: true,
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
		GrantTypes: []providers.GrantType{
			providers.GrantTypeAuthorizationCode, providers.GrantTypeRefreshToken,
		},
	}
	rs := &providers.ResourceServer{
		ID: p.ResourceServerID, Identifier: p.ResourceIdentifier, OUID: p.OrganizationUnitID,
	}
	subject := &providers.Entity{ID: p.SubjectID, Category: providers.EntityCategoryUser}
	req := &model.TokenRequest{ClientID: p.ClientID}
	claims := &tokenservice.RefreshTokenClaims{
		Sub: subject.ID, ClientID: app.ClientID, GrantType: string(providers.GrantTypeAuthorizationCode),
		Claims: map[string]interface{}{delegation.Claim: p.Fingerprint()},
	}
	for _, tc := range []struct {
		name                                                 string
		missingBinding, wrongResource, downscope, roleDenied bool
	}{
		{name: "exact scope"},
		{name: "missing binding", missingBinding: true},
		{name: "wrong resource", wrongResource: true},
		{name: "dropped scope", downscope: true},
		{name: "revoked role", roleDenied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := resourcemock.NewResourceServiceInterfaceMock(t)
			authzProvider := roleauthzmock.NewAuthorizationProviderMock(t)
			handler := &refreshTokenGrantHandler{resourceService: resource, authzService: authzProvider}
			c := *claims
			if tc.missingBinding {
				c.Claims = map[string]interface{}{delegation.Claim: ""}
			} else {
				target := *rs
				if tc.wrongResource {
					target.ID = "other-resource"
				}
				resource.On("GetResourceServerByIdentifier", mock.Anything, rs.Identifier).Return(&target, nil).Once()
				if !tc.wrongResource {
					invalid := []string{}
					if tc.downscope {
						invalid = []string{"read"}
					}
					resource.On("ValidatePermissions", mock.Anything, rs.ID, []string{"read"}).
						Return(invalid, nil).Once()
					if !tc.downscope {
						authzProvider.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
							func(r providers.AccessEvaluationsRequest) bool {
								return len(r.Evaluations) == 1 && r.Evaluations[0].Subject.ID == app.ID &&
									r.Evaluations[0].Subject.Type == providers.EntityCategoryApp.String() &&
									r.Evaluations[0].ResourceServer.ID == rs.ID &&
									r.Evaluations[0].Permission.Name == "read"
							})).Return(&providers.AccessEvaluationsResponse{
							Evaluations: []providers.AccessEvaluationResponse{{Decision: !tc.roleDenied}},
						}, nil).Once()
					}
				}
			}
			scopes, binding, err := handler.resolveRefreshScopes(
				context.Background(), req, app, subject, &c, rs.Identifier, []string{"read"}, nil)
			if tc.missingBinding || tc.wrongResource || tc.downscope || tc.roleDenied {
				if err == nil || err.Error != constants.ErrorInvalidGrant || scopes != nil || binding != "" {
					t.Fatalf("expected fail closed, got %v %q %v", scopes, binding, err)
				}
			} else if err != nil || len(scopes) != 1 || scopes[0] != "read" || binding != p.Fingerprint() {
				t.Fatalf("expected exact delegated scope, got %v %q %v", scopes, binding, err)
			}
		})
	}
}
