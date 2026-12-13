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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// buildRetentionPriorKey is the private-state key under which Create remembers the project's
// retention values from before Terraform took them over, so Delete can put them back.
const buildRetentionPriorKey = "prior_retention_values"

// buildRetentionConsistentReads is how many reads in a row must show a write before it counts as visible.
const buildRetentionConsistentReads = 2

// The service acknowledges a retention update before every replica serves it: a read straight
// after the write can return the old values. buildRetentionAwait polls until reads show them.
var (
	buildRetentionPollInterval time.Duration // zero: the retry package's default
	buildRetentionPollTimeout  time.Duration // zero: the retry package's default
)

// Compile-time interface checks.
var (
	_ resource.Resource                = &BuildRetentionSettingsResource{}
	_ resource.ResourceWithConfigure   = &BuildRetentionSettingsResource{}
	_ resource.ResourceWithImportState = &BuildRetentionSettingsResource{}
)

// BuildRetentionSettingsResource is the framework resource for betterado_build_retention_settings:
// the per-project run, artifact, pull request run and protected-branch retention settings.
type BuildRetentionSettingsResource struct {
	client *client.AggregatedClient
}

// NewBuildRetentionSettingsResource returns a new framework resource.Resource for betterado_build_retention_settings.
func NewBuildRetentionSettingsResource() resource.Resource {
	return &BuildRetentionSettingsResource{}
}

func (r *BuildRetentionSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_retention_settings"
}

// buildRetentionSettingsRule describes one retention rule of the API for the schemas.
type buildRetentionSettingsRule struct {
	name, unit, what string
}

var buildRetentionSettingsRules = []buildRetentionSettingsRule{
	{"purge_runs", "days", "How long pipeline runs are kept"},
	{"purge_artifacts", "days", "How long run artifacts are kept. A shorter run retention overrides a longer one"},
	{"purge_pull_request_runs", "days", "How long pull request pipeline runs are kept"},
	{"retain_runs_per_protected_branch", "runs", "How many runs are kept per protected branch"},
}

func (r *BuildRetentionSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the project the settings belong to.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"project_id": schema.StringAttribute{
			Required:      true,
			Description:   "The ID of the project whose retention settings are managed. Changing it replaces the resource.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		},
	}
	for _, rule := range buildRetentionSettingsRules {
		attrs[rule.name] = schema.Int64Attribute{
			Optional: true,
			Computed: true,
			Description: fmt.Sprintf("%s, in %s. Unset keeps the project's current value. "+
				"The organisation's policy bounds it by `%s_min` and `%s_max`.", rule.what, rule.unit, rule.name, rule.name),
			Validators: []validator.Int64{int64validator.AtLeast(0)},
		}
		for _, bound := range []string{"min", "max"} {
			attrs[rule.name+"_"+bound] = schema.Int64Attribute{
				Computed:    true,
				Description: fmt.Sprintf("The %simum the organisation's policy allows for `%s`.", bound, rule.name),
			}
		}
	}
	resp.Schema = schema.Schema{
		Description: "Manages the build retention settings of a project: how long runs, artifacts and pull request runs " +
			"are kept, and how many runs are kept per protected branch. A project always has these settings, so creating " +
			"the resource adopts them (it records their current values) and destroying it restores the recorded values; a " +
			"resource that was imported has no recorded values and leaves the settings as they are. A value left unset " +
			"is not managed.",
		Attributes: attrs,
	}
}

func (r *BuildRetentionSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("betterado_build_retention_settings: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *BuildRetentionSettingsResource) get(ctx context.Context, project string) (*build.ProjectRetentionSetting, error) {
	got, err := r.client.BuildClient.GetRetentionSettings(ctx, build.GetRetentionSettingsArgs{Project: converter.String(project)})
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, fmt.Errorf("the API returned no retention settings for project %s", project)
	}
	return got, nil
}

// write sends the values and returns the settings once reads show them. The PATCH response alone is
// not enough: the service answers a read from a replica that has not seen the write yet, so a
// resource or data source that reads right after would see the old values. Two consecutive reads
// must show the values.
// accepted, when not nil, is called once the service has accepted the write and before the reads
// that confirm it, so a caller can save state that those reads cannot lose.
func (r *BuildRetentionSettingsResource) write(ctx context.Context, project string, want buildRetentionValues, accepted func()) (*build.ProjectRetentionSetting, error) {
	if _, err := r.client.BuildClient.UpdateRetentionSettings(ctx, build.UpdateRetentionSettingsArgs{
		Project:     converter.String(project),
		UpdateModel: want.updateModel(),
	}); err != nil {
		return nil, err
	}
	if accepted != nil {
		accepted()
	}
	return buildRetentionAwait(ctx, want, func() (*build.ProjectRetentionSetting, error) { return r.get(ctx, project) })
}

// buildRetentionAwait polls read until two consecutive reads show want, within
// buildRetentionPollTimeout, and returns the last of them.
func buildRetentionAwait(ctx context.Context, want buildRetentionValues, read func() (*build.ProjectRetentionSetting, error)) (*build.ProjectRetentionSetting, error) {
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the retention settings to show the requested values",
		Timeout:  buildRetentionPollTimeout,
		Interval: buildRetentionPollInterval,
		Stable:   buildRetentionConsistentReads,
	}, func(context.Context) (*build.ProjectRetentionSetting, bool, error) {
		got, err := read()
		if err != nil {
			return nil, false, err
		}
		return got, want.matches(got), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("the retention settings did not show the requested values within %s", t.Timeout)
		})
	}
	return got, nil
}

func (r *BuildRetentionSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_settings Create: provider client not configured")
		return
	}
	var plan buildRetentionSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()

	current, err := r.get(ctx, project)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build retention settings", err.Error())
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, buildRetentionPriorKey, buildRetentionValuesFromAPI(current))...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Once the service has accepted the write the settings are changed: keep the resource in
	// state (tainted if the confirming reads fail) so that destroying it restores the record.
	kept := plan
	kept.ID = types.StringValue(project)
	final := current
	if want := buildRetentionValuesFromModel(plan); !want.empty() {
		if final, err = r.write(ctx, project, want, func() {
			resp.Diagnostics.Append(adoption.Keep(ctx, &resp.State, &kept)...)
		}); err != nil {
			resp.Diagnostics.AddError("Error updating build retention settings", err.Error())
			return
		}
	}

	plan.ID = types.StringValue(project)
	buildRetentionSettingsFlatten(final, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BuildRetentionSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_settings Read: provider client not configured")
		return
	}
	var state buildRetentionSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.get(ctx, state.ProjectID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading build retention settings", err.Error())
		return
	}
	buildRetentionSettingsFlatten(got, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BuildRetentionSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_settings Update: provider client not configured")
		return
	}
	var plan buildRetentionSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := plan.ProjectID.ValueString()

	var final *build.ProjectRetentionSetting
	var err error
	if want := buildRetentionValuesFromModel(plan); !want.empty() {
		final, err = r.write(ctx, project, want, nil)
	} else {
		final, err = r.get(ctx, project)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error updating build retention settings", err.Error())
		return
	}

	plan.ID = types.StringValue(project)
	buildRetentionSettingsFlatten(final, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts back the values the project had when Terraform took the settings over. A resource
// that was imported has no recorded prior values, so destroying it leaves the settings as they are.
func (r *BuildRetentionSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_settings Delete: provider client not configured")
		return
	}
	var state buildRetentionSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, diags := req.Private.GetKey(ctx, buildRetentionPriorKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(raw) == 0 {
		resp.Diagnostics.Append(adoption.NoRecord("build retention settings of project " + state.ProjectID.ValueString())...)
		return
	}
	var prior buildRetentionValues
	if err := json.Unmarshal(raw, &prior); err != nil {
		resp.Diagnostics.AddError("Error restoring build retention settings",
			fmt.Sprintf("the remembered prior values are unreadable: %s", err))
		return
	}
	if prior.empty() {
		return
	}
	if _, err := r.write(ctx, state.ProjectID.ValueString(), prior, nil); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error restoring build retention settings", err.Error())
	}
}

// ImportState imports the settings of a project by the project ID (or name). The prior values are
// not known for an import, so a later destroy leaves the settings unchanged.
func (r *BuildRetentionSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.Append(diag.NewErrorDiagnostic("Invalid import ID", "expected the project ID"))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
