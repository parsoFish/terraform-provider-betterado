//go:build all || git

package git

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"
)

// validateRepoConfig runs the resource's config validation (ValidateConfig and
// every ConfigValidator) against a config in which name is set, the initialization
// block list holds initBlocks, and parent_repository_id is parentID (nil = unset).
func validateRepoConfig(t *testing.T, parentID *string, initBlocks int) resource.ValidateConfigResponse {
	t.Helper()
	ctx := context.Background()
	r, ok := NewGitRepositoryResource().(*gitRepositoryResource)
	require.True(t, ok)

	sResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)

	typ, ok := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(typ.AttributeTypes))
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	vals["name"] = tftypes.NewValue(tftypes.String, "repo")
	if parentID != nil {
		vals["parent_repository_id"] = tftypes.NewValue(tftypes.String, *parentID)
	}
	initType, ok := typ.AttributeTypes["initialization"].(tftypes.List)
	require.True(t, ok)
	blocks := make([]tftypes.Value, 0, initBlocks)
	for i := 0; i < initBlocks; i++ {
		blockType, ok := initType.ElementType.(tftypes.Object)
		require.True(t, ok)
		bv := make(map[string]tftypes.Value, len(blockType.AttributeTypes))
		for name, at := range blockType.AttributeTypes {
			bv[name] = tftypes.NewValue(at, nil)
		}
		bv["init_type"] = tftypes.NewValue(tftypes.String, "Clean")
		blocks = append(blocks, tftypes.NewValue(blockType, bv))
	}
	vals["initialization"] = tftypes.NewValue(initType, blocks)

	cfg := tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}
	req := resource.ValidateConfigRequest{Config: cfg}
	resp := resource.ValidateConfigResponse{}
	r.ValidateConfig(ctx, req, &resp)
	for _, v := range r.ConfigValidators(ctx) {
		v.ValidateResource(ctx, req, &resp)
	}
	return resp
}

func TestGitRepositoryConfig_initializationWithoutParentIsValid(t *testing.T) {
	resp := validateRepoConfig(t, nil, 1)
	require.False(t, resp.Diagnostics.HasError(), "a Clean repository needs no parent: %v", resp.Diagnostics)
}

func TestGitRepositoryConfig_parentRequiresInitialization(t *testing.T) {
	parent := "00000000-0000-0000-0000-000000000001"
	require.True(t, validateRepoConfig(t, &parent, 0).Diagnostics.HasError(),
		"parent_repository_id without an initialization block must be rejected")
	require.False(t, validateRepoConfig(t, &parent, 1).Diagnostics.HasError(),
		"parent_repository_id with an initialization block is valid")
}
