package release

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &releaseSettingsResource{}
	_ resource.ResourceWithConfigure   = &releaseSettingsResource{}
	_ resource.ResourceWithImportState = &releaseSettingsResource{}
)

// releaseSettingsResource is the terraform-plugin-framework implementation of
// betterado_release_settings: the release retention and compliance settings of
// one project. The settings exist for every project; Create adopts them,
// recording what retain_build was, and Delete puts the recorded value back.
type releaseSettingsResource struct {
	client *client.AggregatedClient
	// restoreTimeout bounds the read-back after a restore; zero uses the default.
	restoreTimeout time.Duration
}

// NewReleaseSettingsResource returns a new framework resource for betterado_release_settings.
func NewReleaseSettingsResource() resource.Resource {
	return &releaseSettingsResource{}
}

func (r *releaseSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_settings"
}

// releaseSettingsReadOnlyInt64 is a value the service reports and does not let a
// project change: it answers a write of any other value with VS402980.
func releaseSettingsReadOnlyInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Computed:      true,
		Description:   description + " Read-only: the service rejects a change.",
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func releaseSettingsReadOnlyPolicy(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:      true,
		Description:   description + " Read-only: the service rejects a change.",
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		Attributes: map[string]schema.Attribute{
			"days_to_keep":     releaseSettingsReadOnlyInt64("The number of days to keep a release in an environment."),
			"releases_to_keep": releaseSettingsReadOnlyInt64("The number of releases to keep in an environment."),
			"retain_build": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the build of a retained release is retained as well.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *releaseSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the release retention settings of an Azure DevOps project. The settings exist for every " +
			"project, so creating the resource adopts them (it records the current retain_build value) and destroying it " +
			"restores the recorded value; a resource that was imported has no recorded value and leaves the settings as they are. " +
			"The service lets a project change one value, retain_build of the default environment retention policy; every other " +
			"retention and compliance value is reported and read-only (a write that changes one is answered with VS402980). " +
			"Only one betterado_release_settings should manage a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The project the settings belong to (the same as project_id).",
				PlanModifiers: []planmodifier.String{useStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the settings belong to.",
				PlanModifiers: []planmodifier.String{requiresReplace()},
			},
			"retention": schema.SingleNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Release retention settings of the project.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"days_to_keep_deleted_releases": releaseSettingsReadOnlyInt64(
						"The number of days a deleted release is kept before it is destroyed.",
					),
					"default_environment_retention_policy": schema.SingleNestedAttribute{
						Optional:      true,
						Computed:      true,
						Description:   "The retention policy a new release definition environment starts with.",
						PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
						Attributes: map[string]schema.Attribute{
							"days_to_keep":     releaseSettingsReadOnlyInt64("The number of days to keep a release in an environment."),
							"releases_to_keep": releaseSettingsReadOnlyInt64("The number of releases to keep in an environment."),
							"retain_build": schema.BoolAttribute{
								Optional:      true,
								Computed:      true,
								Description:   "Whether the build of a retained release is retained as well. The one value a project can change.",
								PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
							},
						},
					},
					"maximum_environment_retention_policy": releaseSettingsReadOnlyPolicy(
						"The upper bound of the retention policy of any release definition environment.",
					),
				},
			},
			"compliance": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "Release compliance settings of the project. Read-only: the service rejects a change.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"check_for_credentials_and_other_secrets": schema.BoolAttribute{
						Computed:      true,
						Description:   "Whether release definitions are scanned for credentials and other secrets.",
						PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
				},
			},
		},
	}
}

func (r *releaseSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

// current reads the stored settings of the plan's project.
func (r *releaseSettingsResource) current(ctx context.Context, projectID, op string) (*releaseapi.ReleaseSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_release_settings "+op+": provider client not configured")
		return nil, diags
	}
	current, err := r.client.ReleaseSettingsClient.GetReleaseSettings(ctx, releasesettings.GetReleaseSettingsArgs{Project: &projectID})
	if err != nil {
		diags.AddError(op+" error", fmt.Sprintf("reading release settings of project %q: %s", projectID, err))
		return nil, diags
	}
	return current, diags
}

// put stores the configured values over current and returns what the service
// answered to the write. The service is eventually consistent, so state is
// built from that answer and never from a read issued after the write.
func (r *releaseSettingsResource) put(ctx context.Context, plan *releaseSettingsModel, current *releaseapi.ReleaseSettings, op string) (*releaseapi.ReleaseSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := plan.ProjectID.ValueString()
	merged, mergeDiags := releaseSettingsApply(ctx, current, plan)
	diags.Append(mergeDiags...)
	if diags.HasError() {
		return nil, diags
	}
	stored, err := r.client.ReleaseSettingsClient.UpdateReleaseSettings(ctx, releasesettings.UpdateReleaseSettingsArgs{
		Project:         &projectID,
		ReleaseSettings: merged,
	})
	if err != nil {
		diags.AddError(op+" error", fmt.Sprintf("updating release settings of project %q: %s", projectID, err))
		return nil, diags
	}
	return stored, diags
}

// write stores the configured values over the stored settings and fills the
// plan from what the service answered to the write.
func (r *releaseSettingsResource) write(ctx context.Context, plan *releaseSettingsModel, op string) diag.Diagnostics {
	current, diags := r.current(ctx, plan.ProjectID.ValueString(), op)
	if diags.HasError() {
		return diags
	}
	stored, putDiags := r.put(ctx, plan, current, op)
	diags.Append(putDiags...)
	if diags.HasError() {
		return diags
	}
	plan.ID = plan.ProjectID
	diags.Append(releaseSettingsFromAPI(plan, stored)...)
	return diags
}

func (r *releaseSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan releaseSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.create(ctx, &plan, resp.Private, &resp.State)...)
}

func (r *releaseSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan releaseSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, &plan, "Update")...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *releaseSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_settings Read: provider client not configured")
		return
	}
	var model releaseSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	settings, err := r.client.ReleaseSettingsClient.GetReleaseSettings(ctx, releasesettings.GetReleaseSettingsArgs{Project: &projectID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release settings of project %q: %s", projectID, err))
		return
	}
	model.ID = model.ProjectID
	resp.Diagnostics.Append(releaseSettingsFromAPI(&model, settings)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Delete puts back the retain_build the project had when the resource adopted
// its settings and reads it back. A resource that was imported has no record
// and leaves the settings as they are. A project that is already gone has
// nothing left to restore.
func (r *releaseSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_settings Delete: provider client not configured")
		return
	}
	var model releaseSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restore(ctx, model.ProjectID.ValueString(), req.Private)...)
}

// ImportState accepts the project id (or name) the settings belong to.
func (r *releaseSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected the ID of the project the release settings belong to.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("retention"), types.ObjectNull(releaseSettingsRetentionAttrTypes))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("compliance"), types.ObjectNull(releaseSettingsComplianceAttrTypes))...)
}
