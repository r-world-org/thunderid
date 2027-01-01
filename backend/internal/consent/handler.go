// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// authorizationConsentHandler reads persisted decisions under the authenticated user's own identity.
type authorizationConsentHandler struct {
	service ConsentServiceInterface
	getUser func(context.Context, string, bool) (*providers.User, *tidcommon.ServiceError)
}

// get reads only finite, active approval records for the specified consent group.
func (h *authorizationConsentHandler) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(serverconst.CacheControlHeaderName, serverconst.CacheControlNoStore)
	ctx := r.Context()
	subject := security.GetSubject(ctx)
	group := r.PathValue("groupId")
	if subject == "" || !security.IsSelfIssued(ctx) || security.IsDelegated(ctx) ||
		security.IsManagementAPIKey(ctx) || security.IsRecordedCaller(ctx) || security.IsRuntimeContext(ctx) ||
		!security.HasSufficientSystemPermission(
			security.GetPermissions(ctx), security.GetSystemPermissions().UserView) {
		writeApprovalError(w, r, http.StatusForbidden, &tidcommon.ErrorUnauthorized)
		return
	}
	if strings.TrimSpace(group) == "" {
		writeApprovalError(w, r, http.StatusBadRequest, &ErrorInvalidRequestFormat)
		return
	}
	// The authenticated subject must resolve as a real user, not as an application or agent.
	user, svcErr := h.getUser(ctx, subject, false)
	if svcErr != nil && svcErr.Type != tidcommon.ClientErrorType {
		writeApprovalError(w, r, http.StatusInternalServerError, &tidcommon.InternalServerError)
		return
	}
	if svcErr != nil || user == nil {
		writeApprovalError(w, r, http.StatusForbidden, &tidcommon.ErrorUnauthorized)
		return
	}
	records, svcErr := h.service.SearchConsents(ctx, ConsentFilter{
		GroupID: group, UserID: subject, ConsentStatus: ConsentStatusActive, IncludeEvidenceOnly: true,
	})
	if svcErr != nil {
		writeApprovalError(w, r, http.StatusInternalServerError, &tidcommon.InternalServerError)
		return
	}
	sysutils.WriteSuccessResponse(ctx, w, http.StatusOK,
		authorizationConsentRecords(records, subject, group, time.Now().Unix()))
}

// revoke withdraws exactly one evidence-only receipt belonging to the authenticated user.
func (h *authorizationConsentHandler) revoke(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(serverconst.CacheControlHeaderName, serverconst.CacheControlNoStore)
	ctx := r.Context()
	subject := security.GetSubject(ctx)
	group, id := r.PathValue("groupId"), r.PathValue("consentId")
	if subject == "" || !security.IsSelfIssued(ctx) || security.IsDelegated(ctx) ||
		security.IsManagementAPIKey(ctx) || security.IsRecordedCaller(ctx) || security.IsRuntimeContext(ctx) ||
		!security.HasSufficientSystemPermission(
			security.GetPermissions(ctx), security.GetSystemPermissions().UserUpdate) {
		writeApprovalError(w, r, http.StatusForbidden, &tidcommon.ErrorUnauthorized)
		return
	}
	if strings.TrimSpace(group) == "" || strings.TrimSpace(id) == "" {
		writeApprovalError(w, r, http.StatusBadRequest, &ErrorInvalidRequestFormat)
		return
	}
	user, svcErr := h.getUser(ctx, subject, false)
	if svcErr != nil && svcErr.Type != tidcommon.ClientErrorType {
		writeApprovalError(w, r, http.StatusInternalServerError, &tidcommon.InternalServerError)
		return
	}
	if svcErr != nil || user == nil {
		writeApprovalError(w, r, http.StatusForbidden, &tidcommon.ErrorUnauthorized)
		return
	}
	records, svcErr := h.service.SearchConsents(ctx, ConsentFilter{
		GroupID: group, UserID: subject, IncludeEvidenceOnly: true,
	})
	if svcErr != nil {
		writeApprovalError(w, r, http.StatusInternalServerError, &tidcommon.InternalServerError)
		return
	}
	record := findOwnedEvidence(records, subject, group, id)
	if record == nil {
		writeApprovalError(w, r, http.StatusNotFound, &ErrorConsentNotFound)
		return
	}
	now := time.Now().Unix()
	if record.ValidityTime <= now || record.Authorizations[0].Status == AuthorizationStatusRejected {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	_, svcErr = h.service.UpdateConsent(ctx, record.ID, &ConsentRequest{
		GroupID: group, ValidityTime: now, Properties: record.Properties,
		Purposes: record.Purposes,
		Authorizations: []ConsentAuthorizationRequest{{
			UserID: subject, Type: AuthorizationTypeAuthorization, Status: AuthorizationStatusRejected,
		}},
	})
	if svcErr != nil {
		writeApprovalError(w, r, http.StatusInternalServerError, &tidcommon.InternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func findOwnedEvidence(records []*Consent, subject, group, id string) *Consent {
	var match *Consent
	for _, record := range records {
		if record == nil || record.ID != id || record.GroupID != group ||
			!record.Properties.EvidenceOnly || record.Properties.OneTime ||
			len(record.Authorizations) != 1 || record.Authorizations[0].UserID != subject {
			continue
		}
		if match != nil {
			return nil
		}
		match = record
	}
	return match
}

// writeApprovalError uses the native management error representation.
func writeApprovalError(w http.ResponseWriter, r *http.Request, status int, svcErr *tidcommon.ServiceError) {
	sysutils.WriteErrorResponse(r.Context(), w, status, apierror.ErrorResponse{
		Code: svcErr.Code, Message: svcErr.Error, Description: svcErr.ErrorDescription,
	})
}

// authorizationConsentRecords returns native facts, never an execution authorization.
func authorizationConsentRecords(records []*Consent, subject, group string, now int64) []authorizationConsentRecord {
	result := make([]authorizationConsentRecord, 0)
	for _, record := range records {
		if record == nil || record.ID == "" || record.GroupID != group || record.Status != ConsentStatusActive ||
			record.ValidityTime <= now || record.Properties.OneTime || len(record.Authorizations) != 1 {
			continue
		}
		auth := record.Authorizations[0]
		if auth.UserID != subject || auth.ID == "" || auth.Status != AuthorizationStatusApproved ||
			!auth.Type.IsValid() || auth.UpdatedTime <= 0 || auth.UpdatedTime > now {
			continue
		}
		for _, purpose := range record.Purposes {
			if purpose.Name != AuthorizationDetailPurposeName(group) {
				continue
			}
			for _, detail := range purpose.Elements {
				if detail.Namespace != NamespaceAuthorizationDetail || !detail.IsUserApproved ||
					detail.Name == "" || detail.TypeID == "" || detail.TypeVersion <= 0 ||
					!validGrantedObject(detail.Granted) {
					continue
				}
				result = append(result, authorizationConsentRecord{
					ConsentID: record.ID, AuthorizationID: auth.ID, Subject: subject, GroupID: group,
					AuthorizationUpdatedAt: auth.UpdatedTime, ExpiresAt: record.ValidityTime,
					DetailID: detail.Name, TypeID: detail.TypeID, TypeVersion: detail.TypeVersion,
					Granted: detail.Granted,
				})
			}
		}
	}
	return result
}

// validGrantedObject rejects empty or invalid data rather than publishing a potentially ambiguous record.
func validGrantedObject(raw json.RawMessage) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && len(object) > 0
}
