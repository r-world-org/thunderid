// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/security"
)

type AuthorizationConsentHandlerTestSuite struct {
	suite.Suite
}

func TestAuthorizationConsentHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(AuthorizationConsentHandlerTestSuite))
}

func (s *AuthorizationConsentHandlerTestSuite) TestManagementPermission() {
	security.ForEachPermissionPlaneForTest(func(plane string) {
		s.Run(plane, func() {
			permission, found := security.ResolveAPIPermission("GET /users/me/authorization-consents/application")
			s.True(found)
			s.NotEmpty(permission)
			s.Equal(security.GetSystemPermissions().UserView, permission)
			permission, found = security.ResolveAPIPermission(
				"DELETE /users/me/authorization-consents/application/receipt")
			s.True(found)
			s.Equal(security.GetSystemPermissions().UserUpdate, permission)
		})
	})
}

func (s *AuthorizationConsentHandlerTestSuite) TestUnauthenticatedAndUntrustedCallerDenied() {
	handler := &authorizationConsentHandler{}
	request := httptest.NewRequest(http.MethodGet, "/users/me/authorization-consents/app", nil)
	request.SetPathValue("groupId", "app")
	recorder := httptest.NewRecorder()
	handler.get(recorder, request)
	s.Equal(http.StatusForbidden, recorder.Code)
	s.Equal("no-store", recorder.Header().Get("Cache-Control"))

	ctx := security.WithSecurityContextTest(request.Context(),
		security.NewSecurityContextForTest("owner", "ou", "external", []string{"system"}, nil))
	recorder = httptest.NewRecorder()
	handler.get(recorder, request.WithContext(ctx))
	s.Equal(http.StatusForbidden, recorder.Code)
}

func (s *AuthorizationConsentHandlerTestSuite) TestOnlyCurrentApprovedDetails() {
	const now int64 = 100
	const otherIdentity = "other"
	valid := func() *Consent {
		return &Consent{
			ID: "consent", GroupID: "app", Status: ConsentStatusActive, ValidityTime: 200,
			Authorizations: []ConsentAuthorization{{
				ID: "approval", UserID: "owner", Type: AuthorizationTypeAuthorization,
				Status: AuthorizationStatusApproved, UpdatedTime: 90,
			}},
			Purposes: []ConsentPurposeItem{{
				Name: AuthorizationDetailPurposeName("app"),
				Elements: []ConsentElementApproval{{
					Name: "detail", Namespace: NamespaceAuthorizationDetail, IsUserApproved: true,
					TypeID: "type", TypeVersion: 1, Granted: json.RawMessage(`{"type":"sync","request":"original"}`),
				}, {
					Name: "scope", Namespace: NamespacePermission, IsUserApproved: true,
				}},
			}},
		}
	}
	result := authorizationConsentRecords([]*Consent{valid()}, "owner", "app", now)
	s.Require().Len(result, 1)
	s.Equal("consent", result[0].ConsentID)
	s.Equal("approval", result[0].AuthorizationID)
	s.Equal("owner", result[0].Subject)
	s.Equal(int64(90), result[0].AuthorizationUpdatedAt)
	s.Equal(int64(200), result[0].ExpiresAt)
	s.JSONEq(`{"type":"sync","request":"original"}`, string(result[0].Granted))

	for _, test := range []struct {
		name string
		edit func(*Consent)
	}{
		{"other user", func(c *Consent) { c.Authorizations[0].UserID = otherIdentity }},
		{"other group", func(c *Consent) { c.GroupID = otherIdentity }},
		{"expired", func(c *Consent) { c.ValidityTime = now }},
		{"unbounded", func(c *Consent) { c.ValidityTime = 0 }},
		{"inactive", func(c *Consent) { c.Status = ConsentStatusExpired }},
		{"one-time", func(c *Consent) { c.Properties.OneTime = true }},
		{"unapproved", func(c *Consent) { c.Authorizations[0].Status = AuthorizationStatusRejected }},
		{"missing approval", func(c *Consent) { c.Authorizations = nil }},
		{"multiple users", func(c *Consent) { c.Authorizations = append(c.Authorizations, c.Authorizations[0]) }},
		{"denied detail", func(c *Consent) { c.Purposes[0].Elements[0].IsUserApproved = false }},
		{"unknown type version", func(c *Consent) { c.Purposes[0].Elements[0].TypeVersion = 0 }},
		{"wrong purpose", func(c *Consent) { c.Purposes[0].Name = otherIdentity }},
		{"malformed grant", func(c *Consent) { c.Purposes[0].Elements[0].Granted = json.RawMessage(`null`) }},
	} {
		s.Run(test.name, func() {
			record := valid()
			test.edit(record)
			s.Empty(authorizationConsentRecords([]*Consent{record}, "owner", "app", now))
		})
	}
}

func (s *AuthorizationConsentHandlerTestSuite) TestFindOwnedEvidence() {
	record := &Consent{
		ID: "receipt", GroupID: "app", Properties: ConsentProperties{EvidenceOnly: true},
		Authorizations: []ConsentAuthorization{{UserID: "owner"}},
	}
	s.Equal(record, findOwnedEvidence([]*Consent{record}, "owner", "app", "receipt"))
	s.Nil(findOwnedEvidence([]*Consent{record}, "other", "app", "receipt"))
	s.Nil(findOwnedEvidence([]*Consent{record}, "owner", "other", "receipt"))
	s.Nil(findOwnedEvidence([]*Consent{record}, "owner", "app", "other"))
	s.Nil(findOwnedEvidence([]*Consent{record, record}, "owner", "app", "receipt"))
	record.Properties.EvidenceOnly = false
	s.Nil(findOwnedEvidence([]*Consent{record}, "owner", "app", "receipt"))
}

func (s *AuthorizationConsentHandlerTestSuite) TestRevokeUnauthenticatedDenied() {
	handler := &authorizationConsentHandler{}
	request := httptest.NewRequest(http.MethodDelete, "/users/me/authorization-consents/app/receipt", nil)
	request.SetPathValue("groupId", "app")
	request.SetPathValue("consentId", "receipt")
	recorder := httptest.NewRecorder()
	handler.revoke(recorder, request)
	s.Equal(http.StatusForbidden, recorder.Code)
	s.Equal("no-store", recorder.Header().Get("Cache-Control"))
}
