package build

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// buildSettingsPriorKey is the private-state key under which Create remembers the settings from
// before Terraform took them over, so Delete can put them back.
const buildSettingsPriorKey = "prior_build_settings"

// buildSettingsConsistentReads is how many reads in a row must show a write before it counts as visible.
const buildSettingsConsistentReads = 2

// The service acknowledges a settings update before every replica serves it: a read straight after
// the write can return the old values. buildSettingsAwait polls until reads show them.
var (
	buildSettingsPollInterval time.Duration // zero: the retry package's default
	buildSettingsPollTimeout  time.Duration // zero: the retry package's default
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &BuildSettingsResource{}
	_ resource.ResourceWithConfigure   = &BuildSettingsResource{}
	_ resource.ResourceWithImportState = &BuildSettingsResource{}
)

// BuildSettingsResource is the framework resource for betterado_build_settings: the default and
// maximum retention policy of builds, and how long deleted builds are kept.
type BuildSettingsResource struct {
	client *client.AggregatedClient
}

// NewBuildSettingsResource returns a new framework resource.Resource for betterado_build_settings.
func NewBuildSettingsResource() resource.Resource {
	return &BuildSettingsResource{}
}

func (r *BuildSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_settings"
}

func (r *BuildSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the build settings: the default and the maximum retention policy of builds and how long " +
			"deleted builds are kept. The settings always exist, so creating the resource adopts them (it records their current " +
			"values) and destroying it restores the recorded values; a resource that was imported has no recorded values and " +
			"leaves the settings as they are. A value left unset is not managed. Only the day counts and minimums can be set: the service ignores a " +
			"change to the branch filters, artifact lists and delete flags, so those are read-only.",
		Attributes: map[string]schema.Attribute{
			"id": buildSettingsResourceIDAttribute(),
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the project whose build settings are managed. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"days_to_keep_deleted_builds_before_destroy": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   buildSettingsDaysDescription,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
			},
			"default_retention_policy": buildSettingsResourcePolicyAttribute(buildSettingsDefaultDoc),
			"maximum_retention_policy": buildSettingsResourcePolicyAttribute(buildSettingsMaximumDoc),
		},
	}
}

func (r *BuildSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("betterado_build_settings: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *BuildSettingsResource) get(ctx context.Context, project *string) (*build.BuildSettings, error) {
	got, err := r.client.BuildClient.GetBuildSettings(ctx, build.GetBuildSettingsArgs{Project: project})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, fmt.Errorf("the API returned no build settings")
	}
	return got, nil
}

// write sends the settings and returns them once reads show them. The PATCH response alone is not
// enough: the service answers a read from a replica that has not seen the write yet, so a refresh
// or data source that reads right after would see the old values. Two consecutive reads must show
// the values.
// accepted, when not nil, is called once the service has accepted the write and before the reads
// that confirm it, so a caller can save state that those reads cannot lose.
func (r *BuildSettingsResource) write(ctx context.Context, project *string, want *build.BuildSettings, accepted func()) (*build.BuildSettings, error) {
	if _, err := r.client.BuildClient.UpdateBuildSettings(ctx, build.UpdateBuildSettingsArgs{Project: project, Settings: want}); err != nil {
		return nil, err
	}
	if accepted != nil {
		accepted()
	}
	return buildSettingsAwait(ctx, want, func() (*build.BuildSettings, error) { return r.get(ctx, project) })
}

// buildSettingsAwait polls read until two consecutive reads show want, within
// buildSettingsPollTimeout, and returns the last of them.
func buildSettingsAwait(ctx context.Context, want *build.BuildSettings, read func() (*build.BuildSettings, error)) (*build.BuildSettings, error) {
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the build settings to show the requested values",
		Timeout:  buildSettingsPollTimeout,
		Interval: buildSettingsPollInterval,
		Stable:   buildSettingsConsistentReads,
	}, func(context.Context) (*build.BuildSettings, bool, error) {
		got, err := read()
		if err != nil {
			return nil, false, err
		}
		return got, buildSettingsShows(want, got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("the build settings did not show the requested values within %s", t.Timeout)
		})
	}
	return got, nil
}

// buildSettingsState maps API settings onto a resource model.
func buildSettingsState(ctx context.Context, project *string, settings *build.BuildSettings, model *buildSettingsModel) diag.Diagnostics {
	days, def, maxi, diags := buildSettingsFlatten(ctx, settings)
	model.ID = types.StringValue(buildSettingsIDFor(project))
	model.DaysToKeepDeletedBuildsBeforeDestroy = days
	model.DefaultRetentionPolicy = def
	model.MaximumRetentionPolicy = maxi
	return diags
}

func (r *BuildSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_settings Create: provider client not configured")
		return
	}
	var plan buildSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := buildSettingsProject(plan.ProjectID)

	current, err := r.get(ctx, project)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build settings", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, buildSettingsPriorKey, current)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Once the service has accepted the write the settings are changed: keep the resource in
	// state (tainted if the confirming reads fail) so that destroying it restores the record.
	kept := plan
	kept.ID = types.StringValue(buildSettingsIDFor(project))
	final, diags := r.apply(ctx, project, current, plan, func() {
		resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(buildSettingsState(ctx, project, final, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// apply writes the plan over the current settings, or returns the current settings when the plan
// changes nothing.
func (r *BuildSettingsResource) apply(ctx context.Context, project *string, current *build.BuildSettings, plan buildSettingsModel, accepted func()) (*build.BuildSettings, diag.Diagnostics) {
	want, diags := buildSettingsMerge(ctx, current, plan)
	if diags.HasError() {
		return nil, diags
	}
	if buildSettingsShows(want, current) {
		return current, diags
	}
	final, err := r.write(ctx, project, want, accepted)
	if err != nil {
		diags.AddError("Error updating build settings", err.Error())
		return nil, diags
	}
	return final, diags
}

func (r *BuildSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_settings Read: provider client not configured")
		return
	}
	var state buildSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := buildSettingsProject(state.ProjectID)
	got, err := r.get(ctx, project)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading build settings", err.Error())
		return
	}
	resp.Diagnostics.Append(buildSettingsState(ctx, project, got, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BuildSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_settings Update: provider client not configured")
		return
	}
	var plan buildSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := buildSettingsProject(plan.ProjectID)
	current, err := r.get(ctx, project)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build settings", err.Error())
		return
	}
	final, diags := r.apply(ctx, project, current, plan, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(buildSettingsState(ctx, project, final, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts back the settings the service had when Terraform took them over. A resource that
// was imported has no recorded prior settings, so destroying it leaves the settings as they are.
func (r *BuildSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_settings Delete: provider client not configured")
		return
	}
	var state buildSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, diags := req.Private.GetKey(ctx, buildSettingsPriorKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(raw) == 0 {
		resp.Diagnostics.Append(adoption.NoRecord("build settings of project " + state.ProjectID.ValueString())...)
		return
	}
	var prior build.BuildSettings
	if err := json.Unmarshal(raw, &prior); err != nil {
		resp.Diagnostics.AddError("Error restoring build settings",
			fmt.Sprintf("the remembered prior settings are unreadable: %s", err))
		return
	}
	if _, err := r.write(ctx, buildSettingsProject(state.ProjectID), &prior, nil); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error restoring build settings", err.Error())
	}
}

// ImportState imports the settings of a project by the project ID or name. The prior settings are
// not known for an import, so a later destroy leaves the settings unchanged.
func (r *BuildSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "expected the project ID or name")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
