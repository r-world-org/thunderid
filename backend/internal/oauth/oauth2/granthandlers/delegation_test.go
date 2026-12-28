// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/authzmock"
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
