// Copyright 2027 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import "testing"

func TestBusinessReviewScopePresence(t *testing.T) {
	appID := "01a2b646-db2a-7df2-8427-427a7fd065f6"
	clientID := "yGCNEB_Dm6xIFesZkJlq7w"
	for _, stage := range []ReviewScopeStage{ReviewScopeRequested, ReviewScopeAsserted, ReviewScopeIssued} {
		for _, tc := range []struct {
			name       string
			scopes     []string
			read, sync bool
		}{
			{"base only", []string{"github-mcp-read", "plane-mcp-read"}, false, false},
			{"both", []string{"argocd-review-read", "argocd-review-sync"}, true, true},
			{"read only", []string{"argocd-review-read"}, true, false},
			{"sync only", []string{"argocd-review-sync"}, false, true},
			{"prefix not exact", []string{"argocd-review-read-other", "argocd-review-sync-other"}, false, false},
		} {
			t.Run(string(stage)+"/"+tc.name, func(t *testing.T) {
				ok, read, sync := businessReviewScopePresence(appID, clientID, stage, tc.scopes)
				if !ok || read != tc.read || sync != tc.sync {
					t.Fatalf("got (%v,%v,%v), expect (true,%v,%v)", ok, read, sync, tc.read, tc.sync)
				}
			})
		}
	}
	for _, tc := range []struct {
		app, client string
		stage       ReviewScopeStage
	}{
		{appID, "different-client", ReviewScopeIssued},
		{"different-app", clientID, ReviewScopeIssued},
		{appID, clientID, ReviewScopeStage("unexpected")},
		{"", "", ReviewScopeRequested},
	} {
		ok, read, sync := businessReviewScopePresence(
			tc.app, tc.client, tc.stage,
			[]string{"argocd-review-read", "argocd-review-sync"},
		)
		if ok || read || sync {
			t.Fatal("non-target request generated diagnostic")
		}
	}
}
