// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
			TypeVersion: 1, Value: raw,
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
