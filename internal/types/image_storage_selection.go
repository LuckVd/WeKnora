package types

import "context"

// imageStorageSelectionContextKey carries the agent's image storage binding
// for the current turn through async boundaries (SSE stream context, sandbox
// artifact collection) that no longer hold the agent object.
type imageStorageSelectionContextKeyType struct{}

var imageStorageSelectionContextKey imageStorageSelectionContextKeyType

// ImageStorageSelection names the storage binding an agent selected for
// image uploads and sandbox artifacts, together with the workspace that owns
// the agent. OwnerTenantID lets storage consumers skip the binding when the
// run executes in a different workspace (shared agent): the caller's
// workspace default must win there, never the owner's config.
type ImageStorageSelection struct {
	BackendID     string
	Provider      string
	OwnerTenantID uint64
}

// EffectiveForTenant reports the (backendID, provider) pair that applies in
// the given workspace. The binding is honored only in the workspace that owns
// the agent; shared runs fall back to that workspace's own defaults.
func (s ImageStorageSelection) EffectiveForTenant(tenantID uint64) (backendID, provider string) {
	if s.OwnerTenantID == 0 || s.OwnerTenantID != tenantID {
		return "", ""
	}
	return s.BackendID, s.Provider
}

// WithImageStorageSelection attaches the turn's image storage binding to ctx.
func WithImageStorageSelection(ctx context.Context, sel ImageStorageSelection) context.Context {
	return context.WithValue(ctx, imageStorageSelectionContextKey, sel)
}

// ImageStorageSelectionFromContext returns the binding installed for this
// turn. ok is false when no agent selection was recorded.
func ImageStorageSelectionFromContext(ctx context.Context) (ImageStorageSelection, bool) {
	sel, _ := ctx.Value(imageStorageSelectionContextKey).(ImageStorageSelection)
	return sel, sel != ImageStorageSelection{}
}
