package types

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestAgentConfigCarriesImageStorageBackendID(t *testing.T) {
	cfg := CustomAgentConfig{
		ImageUploadEnabled:    true,
		ImageStorageBackendID: "b-123",
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if want := `"image_storage_backend_id":"b-123"`; !strings.Contains(string(raw), want) {
		t.Fatalf("config JSON %s does not contain %s", raw, want)
	}
	var back CustomAgentConfig
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.ImageStorageBackendID != "b-123" {
		t.Fatalf("round-trip lost backend id: %q", back.ImageStorageBackendID)
	}
}

func TestAgentConfigOmitsEmptyImageStorageBackendID(t *testing.T) {
	raw, err := json.Marshal(CustomAgentConfig{ImageUploadEnabled: true})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "image_storage_backend_id") {
		t.Fatalf("empty backend id must be omitted, got %s", raw)
	}
}

func TestImageStorageSelectionEffectiveForTenant(t *testing.T) {
	sel := ImageStorageSelection{BackendID: "b-1", Provider: "minio", OwnerTenantID: 7}

	if backendID, provider := sel.EffectiveForTenant(7); backendID != "b-1" || provider != "minio" {
		t.Fatalf("owner workspace must keep the binding, got %q/%q", backendID, provider)
	}
	if backendID, provider := sel.EffectiveForTenant(42); backendID != "" || provider != "" {
		t.Fatalf("shared workspace must ignore the owner's binding, got %q/%q", backendID, provider)
	}
	empty := ImageStorageSelection{}
	if backendID, _ := empty.EffectiveForTenant(7); backendID != "" {
		t.Fatalf("empty selection must resolve to workspace default, got %q", backendID)
	}
}

func TestImageStorageSelectionContext(t *testing.T) {
	ctx := context.Background()
	if _, ok := ImageStorageSelectionFromContext(ctx); ok {
		t.Fatal("no selection should be reported when none was installed")
	}
	sel := ImageStorageSelection{BackendID: "b-9", OwnerTenantID: 3}
	ctx = WithImageStorageSelection(ctx, sel)
	got, ok := ImageStorageSelectionFromContext(ctx)
	if !ok {
		t.Fatal("installed selection must be readable")
	}
	if got.BackendID != "b-9" || got.OwnerTenantID != 3 {
		t.Fatalf("selection mismatch: %+v", got)
	}
}
