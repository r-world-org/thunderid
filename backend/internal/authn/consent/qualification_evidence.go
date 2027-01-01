// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"context"
	"encoding/json"
	"time"

	"github.com/thunder-id/thunderid/internal/consent"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Qualification evidence is initially enabled only for the explicitly registered non-production
// type/version, application and original request. Version 1 pins the retired
// revisions; a new approval must use version 2. Existing evidence read and
// withdrawal are unaffected. No other type's reuse policy is changed.
const (
	qualificationTypeID      = "01a2cf04-394c-78f8-8168-ad5c0d3d7f23"
	qualificationTypeVersion = 2
	qualificationType        = "argocd-pln93-qualification-sync"
	qualificationAppID       = "01a2c53c-8ecb-79b3-bb9b-44f646a2621e"
	qualificationRequestID   = "97191b0d-e818-4815-aaaf-836d4a9aeff7"
)

// qualificationEvidenceExpiry checks the exact registered type and its bounded approval window.
// The signed, native schema-validated granted detail is the only source of these fields.
func qualificationEvidenceExpiry(appID string, detail providers.AuthorizationDetail, now time.Time) (int64, bool) {
	if appID != qualificationAppID || detail.TypeID != qualificationTypeID ||
		detail.TypeVersion != qualificationTypeVersion || detail.Type != qualificationType || detail.ID == "" {
		return 0, false
	}
	var value struct {
		Type          string `json:"type"`
		ApplicationID string `json:"applicationId"`
		Request       string `json:"request"`
		NotBefore     string `json:"notBefore"`
		ExpiresAt     string `json:"expiresAt"`
	}
	if json.Unmarshal(detail.Value, &value) != nil || value.Type != qualificationType ||
		value.ApplicationID != appID || value.Request != qualificationRequestID {
		return 0, false
	}
	start, err := time.Parse(time.RFC3339, value.NotBefore)
	if err != nil {
		return 0, false
	}
	end, err := time.Parse(time.RFC3339, value.ExpiresAt)
	if err != nil || end.Sub(start) > time.Hour || start.Unix() > now.Unix() ||
		end.Unix() <= now.Unix() || end.Unix() <= start.Unix() {
		return 0, false
	}
	return end.Unix(), true
}

// recordQualificationEvidence records only an explicitly granted signed detail. Reusable consent
// searches exclude this row, and a withdrawn/expired original request is not reactivated.
func (s *consentEnforcerService) recordQualificationEvidence(ctx context.Context, appID, userID string,
	granted []providers.AuthorizationDetail) *tidcommon.ServiceError {
	var approval *consent.ConsentRequest
	for _, detail := range granted {
		if detail.TypeID != qualificationTypeID {
			continue
		}
		expiry, ok := qualificationEvidenceExpiry(appID, detail, time.Now())
		if !ok || approval != nil || userID == "" {
			return &ErrorConsentSessionInvalid
		}
		approval = &consent.ConsentRequest{
			GroupID: appID, ValidityTime: expiry,
			Properties: consent.ConsentProperties{EvidenceOnly: true},
			Purposes: []consent.ConsentPurposeItem{{
				Name:     consent.AuthorizationDetailPurposeName(appID),
				Elements: []consent.ConsentElementApproval{detailApproval(detail)},
			}},
			Authorizations: []consent.ConsentAuthorizationRequest{{
				UserID: userID, Type: consent.AuthorizationTypeAuthorization,
				Status: consent.AuthorizationStatusApproved,
			}},
		}
	}
	if approval == nil {
		return nil
	}
	records, svcErr := s.consentService.SearchConsents(ctx, consent.ConsentFilter{
		GroupID: appID, UserID: userID, IncludeEvidenceOnly: true,
	})
	if svcErr != nil {
		return &ErrorConsentSearchFailed
	}
	// An uncertain or duplicate approval is reconciled by native record ID, not re-issued.
	for _, record := range records {
		if record != nil && record.Properties.EvidenceOnly {
			return &ErrorConsentSessionInvalid
		}
	}
	_, svcErr = s.consentService.CreateConsent(ctx, approval)
	if svcErr != nil {
		return &ErrorConsentCreateFailed
	}
	return nil
}
