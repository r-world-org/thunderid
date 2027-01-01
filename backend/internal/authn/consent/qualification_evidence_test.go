// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/consent"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func TestQualificationEvidenceExpiry(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 30, 0, 0, time.UTC)
	value := map[string]string{
		"type": qualificationType, "applicationId": qualificationAppID,
		"request": qualificationRequestID, "notBefore": now.Add(-time.Minute).Format(time.RFC3339),
		"expiresAt": now.Add(time.Minute).Format(time.RFC3339),
	}
	detail := func() providers.AuthorizationDetail {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return providers.AuthorizationDetail{
			ID: "signed-detail", Type: qualificationType, TypeID: qualificationTypeID,
			TypeVersion: qualificationTypeVersion, Value: raw,
		}
	}
	expiry, ok := qualificationEvidenceExpiry(qualificationAppID, detail(), now)
	require.True(t, ok)
	require.Equal(t, now.Add(time.Minute).Unix(), expiry)
	_, ok = qualificationEvidenceExpiry("another-app", detail(), now)
	require.False(t, ok)
	wrong := detail()
	wrong.TypeVersion++
	_, ok = qualificationEvidenceExpiry(qualificationAppID, wrong, now)
	require.False(t, ok)
	wrong.TypeVersion = 1 // Previous schema pins obsolete candidate / rollback revisions.
	_, ok = qualificationEvidenceExpiry(qualificationAppID, wrong, now)
	require.False(t, ok)
	for _, tc := range []struct{ key, value string }{
		{"request", "another-request"},
		{"applicationId", "another-app"},
		{"notBefore", now.Add(time.Second).Format(time.RFC3339)},
		{"expiresAt", now.Format(time.RFC3339)},
		{"expiresAt", now.Add(time.Hour).Format(time.RFC3339)},
		{"expiresAt", "invalid"},
	} {
		t.Run(tc.key+"-"+tc.value, func(t *testing.T) {
			original := value[tc.key]
			value[tc.key] = tc.value
			defer func() { value[tc.key] = original }()
			_, ok := qualificationEvidenceExpiry(qualificationAppID, detail(), now)
			require.False(t, ok)
		})
	}
}

func (s *ConsentEnforcerServiceTestSuite) TestRecordQualificationEvidenceNativeStore() {
	now := time.Now().UTC().Truncate(time.Second)
	expiry := now.Add(10 * time.Minute)
	value, err := json.Marshal(map[string]string{
		"type": qualificationType, "applicationId": qualificationAppID,
		"request": qualificationRequestID, "notBefore": now.Add(-time.Minute).Format(time.RFC3339),
		"expiresAt": expiry.Format(time.RFC3339),
	})
	s.Require().NoError(err)
	detail := providers.AuthorizationDetail{
		ID: "signed-prompt", Type: qualificationType, TypeID: qualificationTypeID,
		TypeVersion: qualificationTypeVersion, Value: value,
	}
	filter := consent.ConsentFilter{
		GroupID: qualificationAppID, UserID: "owner", IncludeEvidenceOnly: true,
	}
	s.mockConsentSvc.On("SearchConsents", mock.Anything, filter).
		Return([]*consent.Consent{}, nil).Once()
	s.mockConsentSvc.On("CreateConsent", mock.Anything, mock.MatchedBy(func(req *consent.ConsentRequest) bool {
		return req.GroupID == qualificationAppID && req.ValidityTime == expiry.Unix() &&
			req.Properties.EvidenceOnly && !req.Properties.OneTime &&
			len(req.Authorizations) == 1 && req.Authorizations[0].UserID == "owner" &&
			req.Authorizations[0].Status == consent.AuthorizationStatusApproved &&
			len(req.Purposes) == 1 && len(req.Purposes[0].Elements) == 1 &&
			req.Purposes[0].Elements[0].TypeID == qualificationTypeID
	})).Return(&consent.Consent{ID: "native-receipt"}, nil).Once()
	s.Nil(s.service.recordQualificationEvidence(context.Background(), qualificationAppID, "owner",
		[]providers.AuthorizationDetail{detail}))

	s.mockConsentSvc.On("SearchConsents", mock.Anything, filter).
		Return([]*consent.Consent{{ID: "native-receipt", Properties: consent.ConsentProperties{EvidenceOnly: true}}},
			nil).Once()
	s.Equal(&ErrorConsentSessionInvalid, s.service.recordQualificationEvidence(
		context.Background(), qualificationAppID, "owner", []providers.AuthorizationDetail{detail}))

	s.mockConsentSvc.On("SearchConsents", mock.Anything, filter).
		Return(nil, &tidcommon.InternalServerError).Once()
	s.Equal(&ErrorConsentSearchFailed, s.service.recordQualificationEvidence(
		context.Background(), qualificationAppID, "owner", []providers.AuthorizationDetail{detail}))

	s.Equal(&ErrorConsentSessionInvalid, s.service.recordQualificationEvidence(
		context.Background(), "another-app", "owner", []providers.AuthorizationDetail{detail}))
	s.Nil(s.service.recordQualificationEvidence(context.Background(), "another-app", "owner", nil))
	s.mockConsentSvc.AssertNumberOfCalls(s.T(), "CreateConsent", 1)
}
