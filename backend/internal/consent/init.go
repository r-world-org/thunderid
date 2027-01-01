// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package consent provides the consent persistence and service layer.
package consent

import (
	"context"
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// SetOfflineSessionTerminator connects consent withdrawal to the existing session lifecycle.
// It is called after both services are constructed to avoid a package-level initialization cycle.
func SetOfflineSessionTerminator(service ConsentServiceInterface, terminator OfflineSessionTerminator) error {
	svc, ok := service.(*consentService)
	if !ok {
		return fmt.Errorf("consent service does not support offline session termination")
	}
	if terminator == nil {
		return fmt.Errorf("offline session terminator is required")
	}
	svc.offlineSessionTerminator = terminator
	return nil
}

// Initialize constructs the consent service.
//
// bus is required: the service publishes the audit event of every consent it creates or updates on it.
func Initialize(
	inboundClientProvider InboundClientProvider, bus eventbus.EventBusInterface,
) (ConsentServiceInterface, error) {
	if bus == nil {
		return nil, errNilEventBus
	}
	return newConsentService(inboundClientProvider, bus)
}

// RegisterAuthorizationConsentRead registers the native data-plane approval record readback.
func RegisterAuthorizationConsentRead(mux *http.ServeMux, service ConsentServiceInterface,
	getUser func(context.Context, string, bool) (*providers.User, *tidcommon.ServiceError)) {
	handler := &authorizationConsentHandler{service: service, getUser: getUser}
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/me/authorization-consents/{groupId}", handler.get, opts))
	mux.HandleFunc(middleware.WithCORS("DELETE /users/me/authorization-consents/{groupId}/{consentId}",
		handler.revoke, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/authorization-consents/{groupId}/{consentId}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/authorization-consents/{groupId}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
}
