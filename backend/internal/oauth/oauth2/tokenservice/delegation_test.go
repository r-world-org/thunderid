// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"testing"

	"github.com/thunder-id/thunderid/internal/oauth/delegation"
)

func TestRefreshDelegationBindingClaim(t *testing.T) {
	builder := &tokenBuilder{}
	ctx := &RefreshTokenBuildContext{DelegationPolicy: "policy-binding"}
	claims, err := builder.buildRefreshTokenClaims(ctx)
	if err != nil || claims[delegation.Claim] != ctx.DelegationPolicy {
		t.Fatalf("refresh token lost its issuer-owned policy binding: %v", err)
	}
	ctx.DelegationPolicy = ""
	claims, err = builder.buildRefreshTokenClaims(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := claims[delegation.Claim]; exists {
		t.Fatal("ordinary refresh grant gained a delegation binding")
	}
}
