// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import (
	"context"
	"slices"

	"github.com/thunder-id/thunderid/internal/system/log"
)

// ReviewScopeStage labels the three existing stages of the Business OAuth grant.
type ReviewScopeStage string

const (
	// ReviewScopeRequested indicates the scopes present in the OAuth request.
	ReviewScopeRequested ReviewScopeStage = "requested"
	// ReviewScopeAsserted indicates the scopes accepted by OAuth authorization checks.
	ReviewScopeAsserted ReviewScopeStage = "asserted"
	// ReviewScopeIssued indicates the scopes issued in the OAuth token.
	ReviewScopeIssued ReviewScopeStage = "issued"
)

func businessReviewScopePresence(appID, clientID string, stage ReviewScopeStage, scopes []string) (bool, bool, bool) {
	if appID != "01a2b646-db2a-7df2-8427-427a7fd065f6" || clientID != "yGCNEB_Dm6xIFesZkJlq7w" {
		return false, false, false
	}
	switch stage {
	case ReviewScopeRequested, ReviewScopeAsserted, ReviewScopeIssued:
	default:
		return false, false, false
	}
	return true, slices.Contains(scopes, "argocd-review-read"), slices.Contains(scopes, "argocd-review-sync")
}

// RecordBusinessReviewScopes is diagnostic-only. It does not change the grant.
// Only fixed stage names and two booleans are logged, never raw scopes, credentials,
// request URLs, user identities, or tokens.
func RecordBusinessReviewScopes(ctx context.Context, appID, clientID string, stage ReviewScopeStage, scopes []string) {
	ok, read, sync := businessReviewScopePresence(appID, clientID, stage, scopes)
	if !ok {
		return
	}
	log.GetLogger().Info(ctx, "Business OAuth Review scope diagnostic",
		log.String("stage", string(stage)), log.Bool("review_read", read), log.Bool("review_sync", sync))
}
