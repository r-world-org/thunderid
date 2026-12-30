// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authz

import (
	"context"
	"encoding/base64"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/flow/flowexec"
	"github.com/thunder-id/thunderid/internal/oauth/delegation"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func (suite *AuthorizeServiceTestSuite) delegationFixture() (delegation.Policy, *providers.OAuthClient,
	*providers.ResourceServer, *oauth2model.OAuthParameters) {
	policy := delegation.Policy{DelegatedApplicationPolicy: config.DelegatedApplicationPolicy{
		Enabled: true, Generation: "fixture-v1", ApplicationID: "test-app-id",
		ClientID: "test-client-id", SubjectID: "test-user", OrganizationUnitID: "fixture-ou",
		ResourceServerID: "fixture-resource", ResourceIdentifier: "https://api.example.com",
		Permissions: []string{"read", "write"},
	}}
	runtime := config.GetServerRuntime()
	before := runtime.Config.OAuth.DelegatedApplications
	runtime.Config.OAuth.DelegatedApplications = []config.DelegatedApplicationPolicy{policy.DelegatedApplicationPolicy}
	suite.T().Cleanup(func() { runtime.Config.OAuth.DelegatedApplications = before })
	app := suite.testApp()
	app.OUID = policy.OrganizationUnitID
	app.EntityCategory = providers.EntityCategoryApp
	app.PKCERequired = true
	app.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodNone
	rs := &providers.ResourceServer{
		ID: policy.ResourceServerID, Identifier: policy.ResourceIdentifier, OUID: policy.OrganizationUnitID,
	}
	params := &oauth2model.OAuthParameters{
		ClientID: app.ClientID, RedirectURI: app.RedirectURIs[0], State: "test-state",
		Resources: []string{rs.Identifier}, PermissionScopes: []string{"read"},
		CodeChallenge: "fixture-challenge", CodeChallengeMethod: "S256",
	}
	return policy, app, rs, params
}

func (suite *AuthorizeServiceTestSuite) TestDelegatedInitiationBindsPolicy() {
	policy, app, rs, params := suite.delegationFixture()
	suite.mockResourceService.EXPECT().GetResourceServerByIdentifier(mock.Anything, rs.Identifier).Return(rs, nil)
	suite.mockResourceService.EXPECT().ValidatePermissions(mock.Anything, rs.ID, []string{"read"}).
		Return([]string{}, nil)
	suite.mockAuthReqStore.EXPECT().AddRequest(mock.Anything, mock.MatchedBy(func(r authRequestContext) bool {
		return r.OAuthParameters.DelegationPolicy == policy.Fingerprint()
	})).Return(testAuthID, nil)
	suite.mockFlowExecService.EXPECT().InitiateFlow(mock.Anything,
		mock.MatchedBy(func(ic *flowexec.FlowInitContext) bool {
			return ic.RuntimeData[delegation.RuntimeKey] == policy.Fingerprint()
		})).Return("test-flow-id", nil)
	result, err := suite.newService().initiateFlowAndStoreRequest(context.Background(), params, app, nil)
	suite.Require().Nil(err)
	suite.Require().NotNil(result)
}

func (suite *AuthorizeServiceTestSuite) TestDelegatedInitiationRejectsPKCEAndDownscope() {
	_, app, rs, params := suite.delegationFixture()
	suite.mockResourceService.EXPECT().GetResourceServerByIdentifier(mock.Anything, rs.Identifier).Return(rs, nil)
	params.CodeChallenge = ""
	_, err := suite.newService().initiateFlowAndStoreRequest(context.Background(), params, app, nil)
	suite.Require().NotNil(err)
	suite.Equal(oauth2const.ErrorAccessDenied, err.Code)
	params.CodeChallenge = "fixture-challenge"
	suite.mockResourceService.EXPECT().ValidatePermissions(mock.Anything, rs.ID, []string{"read"}).
		Return([]string{"read"}, nil)
	_, err = suite.newService().initiateFlowAndStoreRequest(context.Background(), params, app, nil)
	suite.Require().NotNil(err)
	suite.Equal(oauth2const.ErrorAccessDenied, err.Code)
	suite.mockAuthReqStore.AssertNotCalled(suite.T(), "AddRequest", mock.Anything, mock.Anything)
}

func (suite *AuthorizeServiceTestSuite) TestDelegatedCallbackAcceptsOnlyBoundSubset() {
	policy, _, _, params := suite.delegationFixture()
	params.DelegationPolicy = policy.Fingerprint()
	payload := `{"sub":"test-user","authorization_request_id":"test-auth-id","authorized_permissions":"read"}`
	assertion := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + "."
	suite.mockAuthReqStore.EXPECT().GetRequest(mock.Anything, testAuthID).
		Return(true, authRequestContext{OAuthParameters: *params}, nil)
	suite.mockAuthReqStore.EXPECT().ClearRequest(mock.Anything, testAuthID).Return(nil)
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "", "").Return(nil)
	suite.mockAuthzCodeStore.EXPECT().InsertAuthorizationCode(mock.Anything, mock.Anything).Return(nil)
	redirect, err := suite.newService().HandleAuthorizationCallback(context.Background(), testAuthID, assertion)
	suite.Require().Nil(err)
	suite.Contains(redirect, "code=")
}

func (suite *AuthorizeServiceTestSuite) TestDelegatedCallbackRejectsUnrequestedScope() {
	policy, _, _, params := suite.delegationFixture()
	params.DelegationPolicy = policy.Fingerprint()
	payload := `{"sub":"test-user","authorization_request_id":"test-auth-id","authorized_permissions":"write"}`
	assertion := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + "."
	suite.mockAuthReqStore.EXPECT().GetRequest(mock.Anything, testAuthID).
		Return(true, authRequestContext{OAuthParameters: *params}, nil)
	suite.mockAuthReqStore.EXPECT().ClearRequest(mock.Anything, testAuthID).Return(nil)
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, assertion, "", "").Return(nil)
	redirect, err := suite.newService().HandleAuthorizationCallback(context.Background(), testAuthID, assertion)
	suite.Empty(redirect)
	suite.Require().NotNil(err)
	suite.Equal(oauth2const.ErrorAccessDenied, err.Code)
	suite.mockAuthzCodeStore.AssertNotCalled(suite.T(), "InsertAuthorizationCode", mock.Anything, mock.Anything)
}
