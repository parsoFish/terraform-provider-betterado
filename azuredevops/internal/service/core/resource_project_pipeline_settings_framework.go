package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProjectPipelineSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProjectPipelineSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*ProjectPipelineSettingsResource)(nil)
)

// ProjectPipelineSettingsResource is the terraform-plugin-framework implementation
// of betterado_project_pipeline_settings.
type ProjectPipelineSettingsResource struct {
	client *client.AggregatedClient
}

// NewProjectPipelineSettingsResource returns a new resource.Resource.
func NewProjectPipelineSettingsResource() resource.Resource {
	return &ProjectPipelineSettingsResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *ProjectPipelineSettingsResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_project_pipeline_settings"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ProjectPipelineSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages pipeline general settings for an Azure DevOps project. A project always has these settings, " +
			"so creating the resource adopts them (it records their current values) and destroying it restores the recorded " +
			"values; a resource that was imported has no recorded values and leaves the settings as they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
	for name, attr := range projectPipelineSettingsBoolAttributes() {
		resp.Schema.Attributes[name] = attr
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *ProjectPipelineSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

// projectPipelineSettingsOriginalKey is the private-state key under which Create keeps
// the settings the project had before Terraform managed them, so Delete can restore them.
const projectPipelineSettingsOriginalKey = "original_settings"

func (r *ProjectPipelineSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model projectPipelineSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	diags, wrote := r.createSettings(ctx, &model, resp.Private)
	resp.Diagnostics.Append(diags...)
	if wrote {
		// Once the settings are written the resource exists, even when the service does
		// not confirm every value: Terraform must track it (it will be tainted) so that
		// destroying it restores the original settings.
		resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
	}
}

// projectPipelineSettingsPrivateStore is the part of the framework's private state the
// resource uses (satisfied by the request's and the response's Private).
type projectPipelineSettingsPrivateStore interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// createSettings records the project's current settings in private state, writes the
// plan, waits for the service to report it and fills model. wrote says whether the
// settings were written, and so whether model is to be stored even on an error.
func (r *ProjectPipelineSettingsResource) createSettings(ctx context.Context, model *projectPipelineSettingsModel, private projectPipelineSettingsPrivateStore) (diag.Diagnostics, bool) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()

	// Record what the project has now: destroying the resource puts it back.
	original, err := r.client.BuildClient.GetBuildGeneralSettings(r.client.Ctx, build.GetBuildGeneralSettingsArgs{
		Project: converter.String(projectID),
	})
	if err != nil {
		diags.AddError("reading the original project pipeline settings", err.Error())
		return diags, false
	}
	encoded, err := json.Marshal(original)
	if err != nil {
		diags.AddError("recording the original project pipeline settings", err.Error())
		return diags, false
	}
	diags.Append(private.SetKey(ctx, projectPipelineSettingsOriginalKey, encoded)...)
	if diags.HasError() {
		return diags, false
	}

	model.ID = types.StringValue(projectID)
	settled, err := r.writeSettings(ctx, projectID, model)
	if err != nil {
		diags.AddError("creating project pipeline settings", err.Error())
		projectPipelineSettingsFlatten(settled, model, false)
		// Past this point the write was accepted: the resource is tracked (tainted) even when
		// not a single reading came back, so that its record of the original settings survives.
		var afterWrite projectPipelineSettingsAfterWriteError
		return diags, settled != nil || errors.As(err, &afterWrite)
	}
	projectPipelineSettingsFlatten(settled, model, true)
	return diags, true
}

func (r *ProjectPipelineSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model projectPipelineSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.readSettings(ctx, &model); err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading project pipeline settings", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ProjectPipelineSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan projectPipelineSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = state.ID
	settled, err := r.writeSettings(ctx, state.ID.ValueString(), &plan)
	if err != nil {
		resp.Diagnostics.AddError("updating project pipeline settings", err.Error())
		if settled != nil { // record what the service holds, so the next plan shows the difference
			projectPipelineSettingsFlatten(settled, &plan, false)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		}
		return
	}

	projectPipelineSettingsFlatten(settled, &plan, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete puts back the settings the project had when Create took it over (kept in
// private state). A resource that was imported never recorded them: there is nothing to
// restore and the settings stay as they are.
func (r *ProjectPipelineSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model projectPipelineSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.restoreSettings(ctx, model.ID.ValueString(), req.Private)...)
}

func (r *ProjectPipelineSettingsResource) restoreSettings(ctx context.Context, projectID string, private projectPipelineSettingsPrivateStore) diag.Diagnostics {
	var diags diag.Diagnostics
	encoded, d := private.GetKey(ctx, projectPipelineSettingsOriginalKey)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if len(encoded) == 0 {
		diags.Append(adoption.NoRecord("pipeline settings of project " + projectID)...)
		return diags
	}
	var original build.PipelineGeneralSettings
	if err := json.Unmarshal(encoded, &original); err != nil {
		diags.AddError("decoding the original project pipeline settings", err.Error())
		return diags
	}

	current, err := r.client.BuildClient.GetBuildGeneralSettings(r.client.Ctx, build.GetBuildGeneralSettingsArgs{
		Project: converter.String(projectID),
	})
	if err != nil {
		if !utils.ResponseWasNotFound(err) { // a gone project took its settings with it
			diags.AddError("reading project pipeline settings before restoring them", err.Error())
		}
		return diags
	}

	body := projectPipelineSettingsDiff(&original, current)
	if projectPipelineSettingsIsEmpty(body) {
		return diags
	}
	answer, err := r.client.BuildClient.UpdateBuildGeneralSettings(r.client.Ctx, build.UpdateBuildGeneralSettingsArgs{
		Project:     converter.String(projectID),
		NewSettings: body,
	})
	if err != nil {
		if !utils.ResponseWasNotFound(err) {
			diags.AddError("restoring the original project pipeline settings", err.Error())
		}
		return diags
	}
	// The write answers with the settings it left in place: confirm from that
	// answer that the recorded values are back.
	if answer != nil {
		if left := projectPipelineSettingsMismatch(body, answer); len(left) > 0 {
			diags.AddError("restoring the original project pipeline settings",
				"the recorded values could not be put back, the service shows: "+strings.Join(left, ", "))
		}
	}
	return diags
}

// ── ImportState ───────────────────────────────────────────────────────────────

func (r *ProjectPipelineSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	model := projectPipelineSettingsModel{
		ID:        types.StringValue(req.ID),
		ProjectID: types.StringValue(req.ID),
	}
	for _, f := range projectPipelineSettingsFields {
		*f.model(&model) = types.BoolNull()
	}
	if err := r.readSettings(ctx, &model); err != nil {
		resp.Diagnostics.AddError("importing project pipeline settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// Pipeline settings propagate asynchronously: a read straight after the write can still
// return the old values, and for the first second or so reads flip between the old and
// the new value. writeSettings polls until the service has reported every value it sent
// on projectPipelineSettingsSettleReads reads in a row, for at most the settle timeout.
var (
	projectPipelineSettingsSettleTimeout  = 45 * time.Second
	projectPipelineSettingsSettleInterval = time.Second
)

const projectPipelineSettingsSettleReads = 3

// projectPipelineSettingsAfterWriteError marks an error that happened after the service
// accepted the write: the settings are changed, whatever the error says.
type projectPipelineSettingsAfterWriteError struct{ err error }

func (e projectPipelineSettingsAfterWriteError) Error() string { return e.err.Error() }
func (e projectPipelineSettingsAfterWriteError) Unwrap() error { return e.err }

func projectPipelineSettingsAfterWrite(err error) error {
	return projectPipelineSettingsAfterWriteError{err: err}
}

// writeSettings PATCHes the planned values and returns what the service reports once it
// reflects them. On a timeout (or a failed read) it returns the last reading, when
// there is one, with the error: a setting the service never applies is pinned by an
// organization policy.
func (r *ProjectPipelineSettingsResource) writeSettings(ctx context.Context, projectID string, model *projectPipelineSettingsModel) (*build.PipelineGeneralSettings, error) {
	sent := projectPipelineSettingsExpand(model)
	if _, err := r.client.BuildClient.UpdateBuildGeneralSettings(r.client.Ctx, build.UpdateBuildGeneralSettingsArgs{
		Project:     converter.String(projectID),
		NewSettings: sent,
	}); err != nil {
		return nil, err
	}

	// With nothing sent (a plan of unknowns only) there is nothing to wait for.
	needed := projectPipelineSettingsSettleReads
	if projectPipelineSettingsIsEmpty(sent) {
		needed = 1
	}
	var last *build.PipelineGeneralSettings
	err := retry.UntilDiff(ctx, retry.Options{
		What:     "the project pipeline settings to show the write",
		Timeout:  projectPipelineSettingsSettleTimeout,
		Interval: projectPipelineSettingsSettleInterval,
		Stable:   needed,
	}, func(context.Context) (string, error) {
		// The read runs on the client's context: the wait itself honours ctx, and the
		// existing test pins one read for a context cancelled before the first.
		got, err := r.client.BuildClient.GetBuildGeneralSettings(r.client.Ctx, build.GetBuildGeneralSettingsArgs{
			Project: converter.String(projectID),
		})
		if err != nil {
			return "", projectPipelineSettingsAfterWrite(fmt.Errorf("reading the project pipeline settings after writing them: %w", err))
		}
		last = got
		return strings.Join(projectPipelineSettingsMismatch(sent, got), ", "), nil
	})
	var timeout *retry.TimeoutError
	switch {
	case err == nil:
		return last, nil
	case errors.As(err, &timeout):
		if timeout.LastState == "" {
			return last, projectPipelineSettingsAfterWrite(fmt.Errorf("the service kept changing the project pipeline settings for %s after they were written", projectPipelineSettingsSettleTimeout))
		}
		return last, fmt.Errorf("the service did not apply %s within %s; an organization policy may pin the setting",
			timeout.LastState, projectPipelineSettingsSettleTimeout)
	default:
		if errors.As(err, new(projectPipelineSettingsAfterWriteError)) {
			return last, err
		}
		return last, projectPipelineSettingsAfterWrite(err)
	}
}

func (r *ProjectPipelineSettingsResource) readSettings(_ context.Context, model *projectPipelineSettingsModel) error {
	projectID := model.ID.ValueString()
	if projectID == "" {
		projectID = model.ProjectID.ValueString()
	}

	s, err := r.client.BuildClient.GetBuildGeneralSettings(r.client.Ctx, build.GetBuildGeneralSettingsArgs{
		Project: converter.String(projectID),
	})
	if err != nil {
		return err
	}

	model.ProjectID = types.StringValue(projectID)
	projectPipelineSettingsFlatten(s, model, false)
	return nil
}
