package extension

// resource_extension_move_framework.go — the state mover that lets a `moved` block carry a
// betterado_extension_install resource to betterado_extension. The type was removed in 3.0.0:
// it managed the same installed extension (one type per object), and a person upgrading moves
// the state instead of removing and importing it.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/statemove"
)

var _ resource.ResourceWithMoveState = (*ExtensionResource)(nil)

const (
	// extensionMoveSourceType is the removed type this resource takes over.
	extensionMoveSourceType = "betterado_extension_install"
	// extensionMoveSourceSchemaVersion is the schema version betterado_extension_install had in
	// every release that served it (2.0.2 and the 3.0.0 development line): it never set one.
	extensionMoveSourceSchemaVersion = 0
)

// extensionMoveSource is the part of a betterado_extension_install state that the move reads.
type extensionMoveSource struct {
	ID                  types.String `tfsdk:"id"`
	PublisherID         types.String `tfsdk:"publisher_id"`
	ExtensionID         types.String `tfsdk:"extension_id"`
	Version             types.String `tfsdk:"version"`
	Disabled            types.Bool   `tfsdk:"disabled"`
	UninstallReason     types.String `tfsdk:"uninstall_reason"`
	UninstallReasonCode types.String `tfsdk:"uninstall_reason_code"`
}

// extensionMoveSourceSchema declares the attributes of betterado_extension_install the mover
// needs. The state of 2.0.2 holds the first five; the later state also holds the two uninstall
// arguments and the computed values the service reports, which the framework skips as undefined.
func extensionMoveSourceSchema() *schema.Schema {
	return &schema.Schema{Attributes: map[string]schema.Attribute{
		"id":                    schema.StringAttribute{Computed: true},
		"publisher_id":          schema.StringAttribute{Required: true},
		"extension_id":          schema.StringAttribute{Required: true},
		"version":               schema.StringAttribute{Optional: true, Computed: true},
		"disabled":              schema.BoolAttribute{Optional: true, Computed: true},
		"uninstall_reason":      schema.StringAttribute{Optional: true},
		"uninstall_reason_code": schema.StringAttribute{Optional: true},
	}}
}

// MoveState accepts the state of a betterado_extension_install resource of this provider.
func (r *ExtensionResource) MoveState(context.Context) []resource.StateMover {
	return []resource.StateMover{{
		SourceSchema: extensionMoveSourceSchema(),
		StateMover:   extensionMoveFromInstall,
	}}
}

// extensionMoveFromInstall writes the state of betterado_extension from the state of a
// betterado_extension_install resource. The identity, the version, the disabled flag and the two
// uninstall arguments are carried over; everything else the service reports is left null for the
// read that follows the move to fill. A request for any other source is skipped.
func extensionMoveFromInstall(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
	if req.SourceTypeName != extensionMoveSourceType || !statemove.IsThisProvider(req.SourceProviderAddress) {
		return
	}
	if req.SourceSchemaVersion != extensionMoveSourceSchemaVersion {
		resp.Diagnostics.AddError(
			"Cannot move betterado_extension_install",
			fmt.Sprintf("The state of %s has schema version %d; only version %d was ever written by this provider.",
				extensionMoveSourceType, req.SourceSchemaVersion, extensionMoveSourceSchemaVersion),
		)
		return
	}
	if req.SourceState == nil {
		resp.Diagnostics.AddError(
			"Cannot move betterado_extension_install",
			fmt.Sprintf("The state of %s could not be read: it is not valid JSON of the shape this provider wrote.", extensionMoveSourceType),
		)
		return
	}

	var source extensionMoveSource
	resp.Diagnostics.Append(req.SourceState.Get(ctx, &source)...)
	if resp.Diagnostics.HasError() {
		return
	}
	publisherID, extensionID := source.PublisherID.ValueString(), source.ExtensionID.ValueString()
	if strings.TrimSpace(publisherID) == "" || strings.TrimSpace(extensionID) == "" {
		resp.Diagnostics.AddError(
			"Cannot move betterado_extension_install",
			fmt.Sprintf("The state of %s has no publisher_id or no extension_id (publisher_id %q, extension_id %q).", extensionMoveSourceType, publisherID, extensionID),
		)
		return
	}

	id := source.ID
	if strings.TrimSpace(id.ValueString()) == "" {
		id = types.StringValue(publisherID + "/" + extensionID)
	}
	model := extensionModel{
		ID:                  id,
		ExtensionID:         source.ExtensionID,
		PublisherID:         source.PublisherID,
		UninstallReason:     source.UninstallReason,
		UninstallReasonCode: source.UninstallReasonCode,
	}
	model.Version = source.Version
	model.Disabled = source.Disabled
	resp.Diagnostics.Append(resp.TargetState.Set(ctx, extensionInstalledOnly(model))...)
}
