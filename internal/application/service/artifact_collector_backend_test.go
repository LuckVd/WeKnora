package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// The artifact write path is exercised against the production storage stack:
// real StorageBackendService (repo + DB + catalog) resolves concrete local
// backend instances, and artifacts land on the resolved instance's real file
// service. Only the sandbox file source is a stand-in.
type artifactBackendFixture struct {
	db       *gorm.DB
	resolver *StorageBackendService
	catalog  interfaces.ResourceCatalog
	baseDir  string
	backendA string // id of the "art-a" instance (the intended target)
	backendB string // id of the "art-b" instance (workspace default)
}

func newArtifactBackendFixture(t *testing.T, tenantID uint64, defaultBackendID string) *artifactBackendFixture {
	t.Helper()
	baseDir := t.TempDir()
	t.Setenv("STORAGE_TYPE", "local")
	t.Setenv("LOCAL_STORAGE_BASE_DIR", baseDir)
	t.Setenv("APP_EXTERNAL_URL", "")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(
		&types.Tenant{}, &types.StorageBackend{}, &types.StoredResource{},
		&types.ResourceBinding{}, &types.ResourceAccessGrant{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	storageRepo := repository.NewStorageBackendRepository(db)
	catalog := NewResourceCatalog(repository.NewResourceRepository(db))
	resolver := NewStorageBackendService(storageRepo, db, catalog)

	for suffix, prefix := range map[string]string{"a": "art-a", "b": "art-b"} {
		backend := &types.StorageBackend{
			ID: fmt.Sprintf("local-%s-%d", suffix, tenantID), TenantID: tenantID,
			Name: "Local " + strings.ToUpper(suffix), Provider: "local",
			Config: types.StorageBackendConfig{PathPrefix: prefix},
		}
		if err := storageRepo.Create(context.Background(), backend); err != nil {
			t.Fatalf("create backend %s: %v", suffix, err)
		}
	}
	tenant := &types.Tenant{
		ID: tenantID, Name: fmt.Sprintf("Workspace %d", tenantID), DefaultStorageBackendID: &defaultBackendID,
	}
	if err := db.Create(tenant).Error; err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	f := &artifactBackendFixture{
		db: db, resolver: resolver, catalog: catalog, baseDir: baseDir,
		backendA: fmt.Sprintf("local-a-%d", tenantID), backendB: fmt.Sprintf("local-b-%d", tenantID),
	}
	t.Cleanup(func() { _ = os.RemoveAll(baseDir) })
	return f
}

func (f *artifactBackendFixture) source() *fakeSandboxSource {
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

func (f *artifactBackendFixture) storedBackendID(t *testing.T) string {
	t.Helper()
	var resources []types.StoredResource
	if err := f.db.Find(&resources).Error; err != nil {
		t.Fatalf("load stored resources: %v", err)
	}
	if len(resources) != 1 {
		t.Fatalf("want 1 stored resource, got %d", len(resources))
	}
	return resources[0].StorageBackendID
}

// The agent binding owned by this workspace wins: the artifact persists on
// that concrete instance, with the resource row bound to it.
func TestArtifactCollectPersistsOnRealBackendInstance(t *testing.T) {
	f := newArtifactBackendFixture(t, 42, defaultBackendBID(42))
	c := NewArtifactCollector(f.source(), &fakeFileService{}, &fakeStore{}, f.catalog,
		ArtifactCollectorConfig{}, f.resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: f.backendA, OwnerTenantID: 42})
	artifacts, err := c.Collect(ctx, "sess-1", "msg-1", 42, "/workspace/output")
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("attached %d artifacts, want 1", len(artifacts))
	}
	if got := f.storedBackendID(t); got != f.backendA {
		t.Fatalf("resource bound to %q, want backend A %q", got, f.backendA)
	}
	files, _ := filepath.Glob(filepath.Join(f.baseDir, "art-a", "42", "**", "*.html"))
	if len(files) == 0 {
		files, _ = filepath.Glob(filepath.Join(f.baseDir, "art-a", "42", "*.html"))
	}
	if len(files) == 0 {
		t.Fatalf("artifact file not found under %s: %v",
			filepath.Join(f.baseDir, "art-a"), dirTree(t, filepath.Join(f.baseDir, "art-a")))
	}
}

// Without a binding the workspace default receives the artifact.
func TestArtifactCollectPersistsOnWorkspaceDefaultInstance(t *testing.T) {
	f := newArtifactBackendFixture(t, 42, defaultBackendBID(42))
	c := NewArtifactCollector(f.source(), &fakeFileService{}, &fakeStore{}, f.catalog,
		ArtifactCollectorConfig{}, f.resolver)

	artifacts, err := c.Collect(context.Background(), "sess-1", "msg-1", 42, "/workspace/output")
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("attached %d artifacts, want 1", len(artifacts))
	}
	if got := f.storedBackendID(t); got != f.backendB {
		t.Fatalf("resource bound to %q, want workspace default B %q", got, f.backendB)
	}
}

// A stale binding falls back to the workspace default on the real stack.
func TestArtifactCollectStaleBindingFallsBackToDefaultInstance(t *testing.T) {
	f := newArtifactBackendFixture(t, 42, defaultBackendBID(42))
	c := NewArtifactCollector(f.source(), &fakeFileService{}, &fakeStore{}, f.catalog,
		ArtifactCollectorConfig{}, f.resolver)

	ctx := types.WithImageStorageSelection(context.Background(),
		types.ImageStorageSelection{BackendID: "local-missing-42", OwnerTenantID: 42})
	artifacts, err := c.Collect(ctx, "sess-1", "msg-1", 42, "/workspace/output")
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("attached %d artifacts, want 1", len(artifacts))
	}
	if got := f.storedBackendID(t); got != f.backendB {
		t.Fatalf("stale binding must fall back to default B, got %q", got)
	}
}

func defaultBackendBID(tenantID uint64) string {
	return fmt.Sprintf("local-b-%d", tenantID)
}

func dirTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.Walk(root, func(path string, _ os.FileInfo, err error) error {
		if err == nil {
			out = append(out, path)
		}
		return nil
	})
	return out
}
