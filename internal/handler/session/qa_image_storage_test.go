package session

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// A workspace-owned agent keeps its image storage binding.
func TestAgentImageStorageSelectionOwnAgent(t *testing.T) {
	agent := &types.CustomAgent{
		TenantID: 7,
		Config: types.CustomAgentConfig{
			ImageUploadEnabled:    true,
			ImageStorageProvider:  " minio ",
			ImageStorageBackendID: " b-1 ",
		},
	}
	sel := agentImageStorageSelection(agent, 7)
	if sel.BackendID != "b-1" || sel.Provider != "minio" || sel.OwnerTenantID != 7 {
		t.Fatalf("own agent must keep its binding: %+v", sel)
	}
}

// A shared agent must resolve storage in the caller's workspace: the owner's
// binding is dropped entirely.
func TestAgentImageStorageSelectionSharedAgent(t *testing.T) {
	agent := &types.CustomAgent{
		TenantID: 9, // owner workspace
		Config: types.CustomAgentConfig{
			ImageUploadEnabled:    true,
			ImageStorageProvider:  "minio",
			ImageStorageBackendID: "b-owner",
		},
	}
	sel := agentImageStorageSelection(agent, 7) // caller workspace 7
	if sel.BackendID != "" || sel.Provider != "" || sel.OwnerTenantID != 0 {
		t.Fatalf("shared agent must ignore the owner's binding: %+v", sel)
	}
}

// No agent means workspace defaults all the way down.
func TestAgentImageStorageSelectionNilAgent(t *testing.T) {
	sel := agentImageStorageSelection(nil, 7)
	if sel != (types.ImageStorageSelection{}) {
		t.Fatalf("nil agent must produce an empty selection: %+v", sel)
	}
}
