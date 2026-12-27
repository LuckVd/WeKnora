package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// stubImageStorageResolver answers ResolveBackend without a database and
// records every requested backend id.
type stubImageStorageResolver struct {
	backends map[string]*types.StorageBackend
	err      error

	requested []string
}

func (s *stubImageStorageResolver) ResolveBackend(
	_ context.Context, _ *types.Tenant, backendID, _ string,
) (*types.StorageBackend, error) {
	s.requested = append(s.requested, backendID)
	if s.err != nil {
		return nil, s.err
	}
	return s.backends[backendID], nil
}

func (s *stubImageStorageResolver) ResolveFileService(
	_ context.Context, _ *types.Tenant, _ string, _ string, _ string,
) (interfaces.FileService, string, error) {
	return nil, "", nil
}

// Saving a stale or foreign backend id must fail at save time with a readable
// 400 instead of silently falling back to process-wide storage on the next
// chat upload.
func TestAgentImageStorageValidationRejectsUnknownID(t *testing.T) {
	resolver := &stubImageStorageResolver{backends: map[string]*types.StorageBackend{}}
	h := &CustomAgentHandler{storageResolver: resolver}

	err := h.validateAgentImageStorageBackend(agentTenantContext(),
		types.CustomAgentConfig{ImageUploadEnabled: true, ImageStorageBackendID: "b-gone"})

	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, http.StatusBadRequest, appErr.HTTPCode)
	require.Equal(t, []string{"b-gone"}, resolver.requested)
}

func TestAgentImageStorageValidationRejectsResolverError(t *testing.T) {
	resolver := &stubImageStorageResolver{
		backends: map[string]*types.StorageBackend{},
		err:      context.DeadlineExceeded,
	}
	h := &CustomAgentHandler{storageResolver: resolver}

	err := h.validateAgentImageStorageBackend(agentTenantContext(),
		types.CustomAgentConfig{ImageUploadEnabled: true, ImageStorageBackendID: "b-1"})

	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, http.StatusBadRequest, appErr.HTTPCode)
}

func TestAgentImageStorageValidationAcceptsExistingID(t *testing.T) {
	resolver := &stubImageStorageResolver{backends: map[string]*types.StorageBackend{
		"b-1": {ID: "b-1", TenantID: 7, Provider: "minio", Status: types.StorageBackendStatusActive},
	}}
	h := &CustomAgentHandler{storageResolver: resolver}

	require.NoError(t, h.validateAgentImageStorageBackend(agentTenantContext(),
		types.CustomAgentConfig{ImageUploadEnabled: true, ImageStorageBackendID: "b-1"}))
	require.Equal(t, []string{"b-1"}, resolver.requested)
}

// Empty means follow the workspace default and must not touch the resolver.
func TestAgentImageStorageValidationAcceptsEmptyID(t *testing.T) {
	resolver := &stubImageStorageResolver{backends: map[string]*types.StorageBackend{}}
	h := &CustomAgentHandler{storageResolver: resolver}

	require.NoError(t, h.validateAgentImageStorageBackend(agentTenantContext(),
		types.CustomAgentConfig{ImageUploadEnabled: true}))
	require.Empty(t, resolver.requested)
}

// Nil resolver (partially-wired unit tests, desktop builds) leaves the
// selection unchecked, mirroring sandboxConfigs behavior.
func TestAgentImageStorageValidationNilResolver(t *testing.T) {
	h := &CustomAgentHandler{}
	require.NoError(t, h.validateAgentImageStorageBackend(agentTenantContext(),
		types.CustomAgentConfig{ImageUploadEnabled: true, ImageStorageBackendID: "b-1"}))
}
