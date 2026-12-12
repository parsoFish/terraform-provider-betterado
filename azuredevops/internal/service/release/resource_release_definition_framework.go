package release

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure the resource satisfies the framework interface.
var (
	_ resource.Resource                 = &releaseDefinitionFrameworkResource{}
	_ resource.ResourceWithImportState  = &releaseDefinitionFrameworkResource{}
	_ resource.ResourceWithUpgradeState = &releaseDefinitionFrameworkResource{}
	_ resource.ResourceWithModifyPlan   = &releaseDefinitionFrameworkResource{}
)

// releaseDefinitionFrameworkResource is the terraform-plugin-framework implementation of
// betterado_release_definition. CRUD uses the release API client the provider injects
// (framework_provider.go).
type releaseDefinitionFrameworkResource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionResource returns a new framework resource for betterado_release_definition.
func NewReleaseDefinitionResource() resource.Resource {
	return &releaseDefinitionFrameworkResource{}
}

// -------------------------------------------------------------------------
// Metadata / Schema
// -------------------------------------------------------------------------

func (r *releaseDefinitionFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition"
}

// ── State upgraders ───────────────────────────────────────────────────────────

// UpgradeState implements resource.ResourceWithUpgradeState.
// Version 0 → 1: renames the flat environment list to stages (see state_upgrade_v0.go).
func (r *releaseDefinitionFrameworkResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: releaseDefinitionStateUpgraderV0(),
	}
}
