// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"testing"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// This reaches the real redemption path. No current policy exists, but the
// persisted code still carries the old binding; no token builder may be called.
func TestRemovedDelegationPolicyRefusesCodeRedemption(t *testing.T) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	if err := config.InitializeServerRuntime("test", &config.Config{}); err != nil {
		t.Fatal(err)
	}
	handler := &authorizationCodeGrantHandler{}
	app := &providers.OAuthClient{ID: "app-fixture", ClientID: "client-fixture"}
	req := &model.TokenRequest{ClientID: app.ClientID}
	code := &authz.AuthorizationCode{
		ClientID: app.ClientID, AuthorizedUserID: "user-fixture", SubjectID: "user-fixture",
		SubjectCategory: providers.EntityCategoryUser.String(), CodeChallenge: "challenge",
		CodeChallengeMethod: "S256", DelegationPolicy: "removed-policy",
	}
	resp, err := handler.issueTokens(context.Background(), req, app, code,
		providers.GrantTypeAuthorizationCode, log.GetLogger())
	if resp != nil || err == nil || err.Error != constants.ErrorInvalidGrant {
		t.Fatalf("expected invalid_grant, got response=%v error=%v", resp, err)
	}
}
