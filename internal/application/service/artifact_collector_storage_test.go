package service

import (
	"context"
	stderrors "errors"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeStorageResolver scripts (backendID, provider) → file service answers and
// records every request so tests can assert the resolution chain order.
type fakeStorageResolver struct {
	mu        sync.Mutex
	services  map[string]interfaces.FileService // key: backendID + "|" + provider
	errFor    map[string]error
	requested []string
}

func (r *fakeStorageResolver) key(backendID, provider string) string {
	return backendID + "|" + provider
}

func (r *fakeStorageResolver) ResolveBackend(
	_ context.Context, _ *types.Tenant, _ string, _ string,
) (*types.StorageBackend, error) {
	return nil, nil
}

func (r *fakeStorageResolver) ResolveFileService(
	_ context.Context, _ *types.Tenant, backendID, provider, _ string,
) (interfaces.FileService, string, error) {
	r.mu.Lock()
	r.requested = append(r.requested, r.key(backendID, provider))
	svc := r.services[r.key(backendID, provider)]
	err := r.errFor[r.key(backendID, provider)]
	r.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	if svc == nil {
		return nil, "", stderrors.New("fake resolver: no service for " + backendID + "|" + provider)
	}
	return svc, provider, nil
}

func collectorStorageTestSource() *fakeSandboxSource {
	return &fakeSandboxSource{
		entries: map[string][]sandbox.RemoteDirEntry{
			"sess-1": {{
				Path: "/workspace/output/report.html", Name: "report.html",
				Type: sandbox.RemoteEntryFile, Size: 3, ModTime: mustParseTime("2026-07-10T10:20:33Z"),
			}},
		},
		contents: map[string][]byte{"/workspace/output/report.html": []byte("abc")},
	}
}

func collectForStorageTest(ctx context.Context, t *testing.T, c *ArtifactCollector) types.MessageArtifacts {
	t.Helper()
	artifacts, err := c.Collect(ctx, "sess-1", "msg-1", 42, "/workspace/output")
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("Collect() attached %d artifacts, want 1", len(artifacts))
	}
	return artifacts
}

// An agent binding owned by the session's workspace must win: artifacts land
// on that backend's file service.
func TestArtifactCollectPersistsViaAgentBackendBinding(t *testing.T) {
	backendSvc := &fakeFileService{}
	resolver := &fakeStorageResolver{services: map[string]interfaces.FileService{
		"b-1|minio": backendSvc,
		"|":         &fakeFileService{},
	}}
	c := NewArtifactCollector(collectorStorageTestSource(), &fakeFileService{}, &fakeStore{}, nil,
		ArtifactCollectorConfig{}, resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "b-1", Provider: "minio", OwnerTenantID: 42})
	artifacts := collectForStorageTest(ctx, t, c)

	if !strings.HasPrefix(artifacts[0].URL, "fake://") || len(backendSvc.saved) != 1 {
		t.Fatalf("artifact did not reach the bound backend service: %v (saved=%v)", artifacts[0].URL, backendSvc.saved)
	}
	if got := resolver.requested; len(got) == 0 || got[0] != "b-1|minio" {
		t.Fatalf("resolver requests = %v, want first = b-1|minio", got)
	}
}

// A shared agent's binding (owner ≠ artifacts workspace) must be ignored; the
// workspace default resolves instead.
func TestArtifactCollectIgnoresOwnerBindingForOtherWorkspace(t *testing.T) {
	defaultSvc := &fakeFileService{}
	ownerBackendSvc := &fakeFileService{}
	resolver := &fakeStorageResolver{services: map[string]interfaces.FileService{
		"|":         defaultSvc,
		"b-1|":      ownerBackendSvc,
		"b-1|minio": ownerBackendSvc,
	}}
	c := NewArtifactCollector(collectorStorageTestSource(), &fakeFileService{}, &fakeStore{}, nil,
		ArtifactCollectorConfig{}, resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "b-1", Provider: "minio", OwnerTenantID: 7})
	artifacts := collectForStorageTest(ctx, t, c)

	if len(defaultSvc.saved) != 1 || len(ownerBackendSvc.saved) != 0 {
		t.Fatalf("shared-agent binding must be ignored: default=%v owner=%v", defaultSvc.saved, ownerBackendSvc.saved)
	}
	if got := resolver.requested; len(got) == 0 || got[0] != "|" {
		t.Fatalf("resolver requests = %v, want first = | (workspace default)", got)
	}
	if artifacts[0].URL == "" {
		t.Fatal("artifact URL must be populated")
	}
}

// Without any selection the workspace default still wins over the process
// file service when one resolves.
func TestArtifactCollectUsesWorkspaceDefaultWithoutSelection(t *testing.T) {
	defaultSvc := &fakeFileService{}
	resolver := &fakeStorageResolver{services: map[string]interfaces.FileService{
		"|": defaultSvc,
	}}
	c := NewArtifactCollector(collectorStorageTestSource(), &fakeFileService{}, &fakeStore{}, nil,
		ArtifactCollectorConfig{}, resolver)

	artifacts := collectForStorageTest(context.Background(), t, c)
	if len(defaultSvc.saved) != 1 {
		t.Fatalf("artifact must land on the workspace default backend: %v", defaultSvc.saved)
	}
	if artifacts[0].URL == "" {
		t.Fatal("artifact URL must be populated")
	}
}

// A stale binding degrades to the workspace default, not to process storage.
func TestArtifactCollectFallsBackToWorkspaceDefaultWhenBackendMissing(t *testing.T) {
	defaultSvc := &fakeFileService{}
	resolver := &fakeStorageResolver{
		services: map[string]interfaces.FileService{"|": defaultSvc},
		errFor:   map[string]error{"b-1|": stderrors.New("storage backend is not active")},
	}
	c := NewArtifactCollector(collectorStorageTestSource(), &fakeFileService{}, &fakeStore{}, nil,
		ArtifactCollectorConfig{}, resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "b-1", OwnerTenantID: 42})
	collectForStorageTest(ctx, t, c)

	if len(defaultSvc.saved) != 1 {
		t.Fatalf("artifact must fall back to the workspace default backend: %v", defaultSvc.saved)
	}
	if got := resolver.requested; len(got) != 2 || got[0] != "b-1|" || got[1] != "|" {
		t.Fatalf("resolver requests = %v, want b-1| then |", got)
	}
}

// When the whole tenant chain fails, the process-wide file service keeps the
// turn's artifacts instead of losing them.
func TestArtifactCollectFallsBackToProcessServiceWhenResolutionFails(t *testing.T) {
	processSvc := &fakeFileService{}
	resolver := &fakeStorageResolver{errFor: map[string]error{
		"|":    stderrors.New("no storage config"),
		"b-1|": stderrors.New("storage backend not found"),
	}}
	c := NewArtifactCollector(collectorStorageTestSource(), processSvc, &fakeStore{}, nil,
		ArtifactCollectorConfig{}, resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "b-1", OwnerTenantID: 42})
	artifacts := collectForStorageTest(ctx, t, c)

	if len(processSvc.saved) != 1 {
		t.Fatalf("artifact must fall back to the process file service: %v", processSvc.saved)
	}
	if artifacts[0].URL == "" {
		t.Fatal("artifact URL must be populated")
	}
}

// Without a resolver the collector keeps the process-wide file service.
func TestArtifactCollectKeepsProcessServiceWithoutResolver(t *testing.T) {
	processSvc := &fakeFileService{}
	c := NewArtifactCollector(collectorStorageTestSource(), processSvc, &fakeStore{}, nil, ArtifactCollectorConfig{})

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "b-1", OwnerTenantID: 42})
	artifacts := collectForStorageTest(ctx, t, c)
	if len(processSvc.saved) != 1 || artifacts[0].URL == "" {
		t.Fatalf("no-resolver deployments must keep the process service: %v", processSvc.saved)
	}
}
