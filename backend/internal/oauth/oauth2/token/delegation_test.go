// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package token

import (
	"context"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func (suite *TokenServiceTestSuite) TestDelegatedClientCredentialsDeniedBeforeDispatch() {
	p := config.DelegatedApplicationPolicy{
		Enabled: true, Generation: "fixture-v1", ApplicationID: "app-fixture",
		ClientID: "client-fixture", SubjectID: "user-fixture", OrganizationUnitID: "ou-fixture",
		ResourceServerID: "resource-fixture", ResourceIdentifier: "https://example.test/mcp",
		Permissions: []string{"read"},
	}
	config.ResetServerRuntime()
	suite.T().Cleanup(config.ResetServerRuntime)
	suite.Require().NoError(config.InitializeServerRuntime("test", &config.Config{
		OAuth: config.OAuthConfig{DelegatedApplications: []config.DelegatedApplicationPolicy{p}},
	}))
	app := &providers.OAuthClient{
		ID: p.ApplicationID, ClientID: p.ClientID, OUID: p.OrganizationUnitID,
		EntityCategory: providers.EntityCategoryApp, PKCERequired: true,
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
		GrantTypes: []providers.GrantType{
			providers.GrantTypeAuthorizationCode, providers.GrantTypeRefreshToken,
		},
	}
	suite.True(delegationAllowsTokenGrant(app, providers.GrantTypeAuthorizationCode))
	suite.True(delegationAllowsTokenGrant(app, providers.GrantTypeRefreshToken))
	req := &model.TokenRequest{
		ClientID: app.ClientID, GrantType: string(providers.GrantTypeClientCredentials),
	}
	response, err := suite.newService().ProcessTokenRequest(context.Background(), req, app)
	suite.Nil(response)
	suite.Require().NotNil(err)
	suite.Equal(constants.ErrorUnauthorizedClient, err.Error)
	suite.Equal("Application delegation refused", err.ErrorDescription)
	suite.mockGrantProvider.AssertNotCalled(suite.T(), "GetGrantHandler", mock.Anything)
}
