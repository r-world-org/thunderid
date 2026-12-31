// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const migratedDefaultFlowID = "01900000-0000-7000-8000-000000000061"

const migratedFlowDocument = `resource_type: flow
id: 01900000-0000-7000-8000-000000000061
name: Default Authentication Flow
handle: default-flow
flowType: AUTHENTICATION
`

func migratedRequest(content string) *ImportRequest {
	no := false
	return &ImportRequest{
		Content: content, PreserveExisting: true,
		Options: &ImportOptions{Upsert: &no, ContinueOnError: &no, Target: "runtime"},
	}
}

func TestMigratedBootstrapRetainsReferencedFlowAndApplication(t *testing.T) {
	// The old flow may have dependent clients and custom graph/version. No update
	// (or dependency bypass) may be called: only the exact-ID read is expected.
	flows := newFlowAdapterMock(t)
	flows.EXPECT().GetFlow(mock.Anything, migratedDefaultFlowID).
		Return(&providers.CompleteFlowDefinition{ID: migratedDefaultFlowID}, nil).Once()
	const appID = "01900000-0000-7000-8000-000000000060"
	apps := &fakeApplicationService{existing: map[string]*providers.Application{
		appID: {ID: appID, Name: "Existing Console"},
	}}
	svc := &importService{flowService: flows, applicationService: apps}
	content := migratedFlowDocument + "\n---\nresource_type: application\nid: " + appID +
		"\nname: Default Console\n"
	res, err := svc.importResources(security.WithRuntimeContext(context.Background()), migratedRequest(content))
	require.Nil(t, err)
	require.Zero(t, res.Summary.Failed)
	require.Len(t, res.Results, 2)
	for _, outcome := range res.Results {
		require.Equal(t, operationSkip, outcome.Operation)
		require.Equal(t, statusSuccess, outcome.Status)
	}
	require.Empty(t, apps.sequence)
}

func TestMigratedBootstrapMissingFlowGoesToNormalCreatePath(t *testing.T) {
	flows := newFlowAdapterMock(t)
	flows.EXPECT().GetFlow(mock.Anything, migratedDefaultFlowID).
		Return(nil, &flowmgt.ErrorFlowNotFound).Once()
	svc := &importService{flowService: flows}
	docs, err := parseDocuments(migratedFlowDocument)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	_, decided := svc.preserveMigratedDefault(security.WithRuntimeContext(context.Background()), docs[0])
	require.False(t, decided, "missing flow must pass through native create/validation")
}

func TestMigratedBootstrapLookupErrorIsNotMissing(t *testing.T) {
	flows := newFlowAdapterMock(t)
	flows.EXPECT().GetFlow(mock.Anything, migratedDefaultFlowID).
		Return(nil, &tidcommon.InternalServerError).Once()
	svc := &importService{flowService: flows}
	res, err := svc.importResources(security.WithRuntimeContext(context.Background()),
		migratedRequest(migratedFlowDocument))
	require.Nil(t, err)
	require.Equal(t, 1, res.Summary.Failed)
	require.Equal(t, statusFailed, res.Results[0].Status)
}

func TestMigratedBootstrapCannotBeActivatedByPublicImport(t *testing.T) {
	var req ImportRequest
	require.NoError(t, json.Unmarshal([]byte(`{"preserveExisting":true,"content":"x"}`), &req))
	require.False(t, req.PreserveExisting)
	svc := &importService{}
	_, err := svc.importResources(context.Background(), migratedRequest(migratedFlowDocument))
	require.NotNil(t, err)
	req = *migratedRequest(migratedFlowDocument)
	yes := true
	req.Options.Upsert = &yes
	_, err = svc.importResources(security.WithRuntimeContext(context.Background()), &req)
	require.NotNil(t, err)
}

func TestMigratedBootstrapDoesNotRecreateMissingApplication(t *testing.T) {
	svc := &importService{applicationService: &fakeApplicationService{}}
	req := migratedRequest("resource_type: application\nid: 01900000-0000-7000-8000-000000000060\nname: Console\n")
	res, err := svc.importResources(security.WithRuntimeContext(context.Background()), req)
	require.Nil(t, err)
	require.Equal(t, 1, res.Summary.Failed)
	require.Contains(t, res.Results[0].Message, "required migrated")
}
