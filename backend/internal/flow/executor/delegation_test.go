// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/oauth/delegation"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

func TestManagedApplicationFlowUsesOnlyApplicationRole(t *testing.T) {
	config.ResetServerRuntime()
	t.Cleanup(config.ResetServerRuntime)
	p := config.DelegatedApplicationPolicy{
		Enabled: true, Generation: "fixture-v1", ApplicationID: "app-fixture", ClientID: "client-fixture",
		SubjectID: "user-fixture", OrganizationUnitID: "ou-fixture", ResourceServerID: "resource-fixture",
		ResourceIdentifier: "https://example.test/mcp",
		Permissions:        []string{"github-mcp-read", "plane-mcp-read", "kubernetes-mcp-read", "grafana-mcp-read"},
	}
	cfg := &config.Config{OAuth: config.OAuthConfig{DelegatedApplications: []config.DelegatedApplicationPolicy{p}}}
	if err := config.InitializeServerRuntime("test", cfg); err != nil {
		t.Fatal(err)
	}
	policy, found := delegation.Find(p.ApplicationID, p.ClientID)
	if !found || policy.Fingerprint() == "" {
		t.Fatal("managed policy not found")
	}
	rs := &providers.ResourceServer{ID: p.ResourceServerID, Identifier: p.ResourceIdentifier,
		OUID: p.OrganizationUnitID}
	resource := resourcemock.NewResourceServiceInterfaceMock(t)
	resource.On("GetResourceServerByIdentifier", mock.Anything, rs.Identifier).Return(rs, nil).Once()
	authUser := newAuthzAuthenticatedAuthUser()
	authn := managermock.NewAuthnProviderManagerMock(t)
	authn.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: p.SubjectID, EntityCategory: "user"}, nil).Once()
	authz := authzmock.NewAuthorizationProviderMock(t)
	authz.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
		if len(req.Evaluations) != len(p.Permissions) {
			return false
		}
		for i, e := range req.Evaluations {
			if e.Subject.ID != p.ApplicationID || e.Subject.Category != "app" ||
				len(e.Subject.GroupIDs) != 0 || len(e.Subject.RoleIDs) != 0 ||
				e.ResourceServer.ID != p.ResourceServerID || e.Permission.Name != p.Permissions[i] {
				return false
			}
		}
		return true
	})).Return(&providers.AccessEvaluationsResponse{Evaluations: []providers.AccessEvaluationResponse{
		{Decision: true}, {Decision: true}, {Decision: true}, {Decision: true},
	}}, nil).Once()
	entity := entityprovidermock.NewEntityProviderInterfaceMock(t)
	exec := createTestAuthzExecutorWithResource(t, authz, entity, authn, resource)
	resp, err := exec.Execute(&providers.NodeContext{
		Context: context.Background(), FlowType: providers.FlowTypeAuthentication, AuthUser: authUser,
		Application: providers.Application{ID: p.ApplicationID, OUID: p.OrganizationUnitID},
		RuntimeData: map[string]string{
			common.RuntimeKeyClientID:                 p.ClientID,
			common.RuntimeKeyAuthorizationRequestID:   "request-fixture",
			common.RuntimeKeyResourceServerIdentifier: p.ResourceIdentifier,
			requestedPermissionsKey:                   strings.Join(p.Permissions, " "),
			delegation.RuntimeKey:                     policy.Fingerprint(),
		},
	})
	if err != nil || resp == nil || resp.Status != providers.ExecComplete ||
		resp.RuntimeData[authorizedPermissionsKey] != strings.Join(p.Permissions, " ") {
		t.Fatalf("delegated flow did not grant exact application permission set: %v", err)
	}
}
