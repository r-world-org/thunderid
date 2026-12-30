// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// preserveMigratedDefault is a read-before-create boundary for the built-in migration bootstrap
// bundle only. Existing documents are not replayed (including their membership/assignment
// side effects). Every missing document still goes through the native create path and validators.
// Unknown kinds, ambiguous matches, and non-not-found lookup errors stop the migration.
func (s *importService) preserveMigratedDefault(ctx context.Context, doc parsedDocument) (ImportItemOutcome, bool) {
	var key struct {
		ID      string `yaml:"id"`
		Name    string `yaml:"name"`
		Handle  string `yaml:"handle"`
		Channel string `yaml:"channel"`
	}
	if err := doc.Node.Decode(&key); err != nil {
		return decodeErrorOutcome(doc.ResourceType, key.ID, key.Name, err), true
	}
	skip := func(id, message string) (ImportItemOutcome, bool) {
		result := successOutcome(doc.ResourceType, id, key.Name, operationSkip)
		result.Message = message
		return result, true
	}
	fail := func(message string) (ImportItemOutcome, bool) {
		return ImportItemOutcome{
			ResourceType: doc.ResourceType, ResourceID: key.ID, ResourceName: key.Name,
			Operation: operationSkip, Status: statusFailed, Code: ErrorInvalidImportRequest.Code, Message: message,
		}, true
	}
	// These sections are writable overlays, not create-only resources. Retain the migrated
	// configuration and translations exactly; new defaults must be separately reconciled.
	if doc.ResourceType == resourceTypeTranslation || doc.ResourceType == resourceTypeServerConfig {
		return skip(key.ID, "retained migrated global configuration; no default overlay replay")
	}
	// The newly split CP must register its gateway with the supplied key. A pre-existing
	// gateway cannot be assumed to hold that key; require a new migrated copy instead.
	if doc.ResourceType == resourceTypeGateway {
		if s.gatewayService == nil || key.Name == "" {
			return fail("migration gateway adapter or name missing")
		}
		existing, err := s.findGatewayByName(ctx, key.Name)
		if err != nil {
			return serviceErrorOutcome(doc.ResourceType, "", key.Name, operationCreate, err), true
		}
		if existing != nil {
			return fail("migration gateway already registered; refusing to rotate or reuse an unverified key")
		}
		return ImportItemOutcome{}, false
	}
	if key.ID == "" {
		return fail("migration default document requires an exact resource ID")
	}
	var err *tidcommon.ServiceError
	switch doc.ResourceType {
	case resourceTypeOrganizationUnit:
		if s.ouService == nil {
			return fail("organization unit adapter unavailable")
		}
		_, err = s.ouService.GetOrganizationUnit(ctx, key.ID)
	case resourceTypeEntityType, resourceTypeAgentType:
		if s.entityTypeService == nil {
			return fail("entity type adapter unavailable")
		}
		category := entitytype.TypeCategoryUser
		if doc.ResourceType == resourceTypeAgentType {
			category = entitytype.TypeCategoryAgent
		}
		_, err = s.entityTypeService.GetEntityType(ctx, category, key.ID, false)
	case resourceTypeResourceServer:
		if s.resourceService == nil {
			return fail("resource server adapter unavailable")
		}
		_, err = s.resourceService.GetResourceServer(ctx, key.ID)
	case resourceTypeFlow:
		if s.flowService == nil {
			return fail("flow adapter unavailable")
		}
		_, err = s.flowService.GetFlow(ctx, key.ID)
	case resourceTypeTheme:
		if s.themeService == nil {
			return fail("theme adapter unavailable")
		}
		_, err = s.themeService.GetTheme(ctx, key.ID)
	case resourceTypeLayout:
		if s.layoutService == nil {
			return fail("layout adapter unavailable")
		}
		_, err = s.layoutService.GetLayout(ctx, key.ID)
	case resourceTypeApplication:
		if s.applicationService == nil {
			return fail("application adapter unavailable")
		}
		_, err = s.applicationService.GetApplication(ctx, key.ID)
	case resourceTypeUser:
		if s.userService == nil {
			return fail("user adapter unavailable")
		}
		_, err = s.userService.GetUser(ctx, key.ID, false)
	case resourceTypeGroup:
		if s.groupService == nil {
			return fail("group adapter unavailable")
		}
		_, err = s.groupService.GetGroup(ctx, key.ID, false)
	case resourceTypeRole:
		if s.roleService == nil {
			return fail("role adapter unavailable")
		}
		_, err = s.roleService.GetRoleWithPermissions(ctx, key.ID)
	case resourceTypeNotificationTemplate:
		if s.notifTemplateService == nil || key.Handle == "" || key.Channel == "" {
			return fail("notification template adapter, channel or handle missing")
		}
		existing, lookupErr := s.notifTemplateService.GetTemplateByHandle(ctx,
			notificationtemplate.ChannelType(key.Channel), key.Handle)
		if lookupErr == nil && existing == nil {
			return ImportItemOutcome{}, false
		}
		if lookupErr == nil && existing.ID != key.ID {
			return fail("migration template handle identifies a different resource; explicit reconciliation required")
		}
		err = lookupErr
	default:
		return fail("unsupported migrated bootstrap resource kind")
	}
	if err == nil {
		return skip(key.ID, "retained existing migrated resource")
	}
	if isNotFoundServiceError(err) {
		// A migrated identity must already contain its foundational defaults. Never
		// recreate an administrator, reset its credentials, or replace authorization
		// structures that an operator intentionally removed.
		switch doc.ResourceType {
		case resourceTypeOrganizationUnit, resourceTypeEntityType, resourceTypeAgentType,
			resourceTypeResourceServer, resourceTypeApplication, resourceTypeUser,
			resourceTypeGroup, resourceTypeRole:
			return fail("required migrated identity/configuration resource missing; explicit reconciliation required")
		}
		return ImportItemOutcome{}, false
	}
	return serviceErrorOutcome(doc.ResourceType, key.ID, key.Name, operationSkip, err), true
}
