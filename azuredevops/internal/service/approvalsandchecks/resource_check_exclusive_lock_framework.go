package approvalsandchecks

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ resource.Resource                = (*ExclusiveLockResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExclusiveLockResource)(nil)
	_ resource.ResourceWithImportState = (*ExclusiveLockResource)(nil)
)

type ExclusiveLockResource struct {
	client *client.AggregatedClient
}

func NewExclusiveLockResource() resource.Resource {
	return &ExclusiveLockResource{}
}

func (r *ExclusiveLockResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_exclusive_lock"
}

func (r *ExclusiveLockResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

func (r *ExclusiveLockResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    exclusiveLockProjectIDValidators(),
			},
			"target_resource_id": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    exclusiveLockNonBlankValidators(),
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
				Validators:    exclusiveLockTargetResourceTypeValidators(),
			},
			"timeout": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkUseStateForUnknownInt64Val()},
				Validators:    exclusiveLockTimeoutValidators(),
			},
			"lock_behavior": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "What happens to runs waiting for the lock: `sequential` queues every run, `runLatest` keeps only the latest. Defaults to `sequential`, which is what the service applies when none is set.",
				Default:     staticCheckString(exclusiveLockBehaviorSequential),
				Validators:  exclusiveLockBehaviorValidators(),
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
			},
			"target_resource_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name the service gives the target resource.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"check_type_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the check type, assigned by the service.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that configured the check.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The time the check was configured (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the check.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the check was last modified (RFC 3339, UTC).",
			},
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports for the check configuration; null when it reports none.",
				Attributes: map[string]schema.Attribute{
					"type":             schema.StringAttribute{Computed: true, Description: "The severity, `error` or `warning`."},
					"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
					"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
				},
			},
		},
	}
}

type exclusiveLockModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	LockBehavior       types.String `tfsdk:"lock_behavior"`
	Version            types.Int64  `tfsdk:"version"`
	TargetResourceName types.String `tfsdk:"target_resource_name"`
	CheckTypeName      types.String `tfsdk:"check_type_name"`
	CreatedBy          types.String `tfsdk:"created_by"`
	CreatedOn          types.String `tfsdk:"created_on"`
	ModifiedBy         types.String `tfsdk:"modified_by"`
	ModifiedOn         types.String `tfsdk:"modified_on"`
	Issue              types.Object `tfsdk:"issue"`
}

func (r *ExclusiveLockResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model exclusiveLockModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check := expandExclusiveLockFW(&model)
	created, err := r.client.PipelinesChecksClientExtras.AddCheckConfiguration(r.client.Ctx, pipelineschecksextras.AddCheckConfigurationArgs{
		Project: converter.String(model.ProjectID.ValueString()), Configuration: check,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating exclusive lock check", err.Error())
		return
	}
	// The service can still serve the previous revision for a moment after a write, so the
	// state is the plan completed with what the write itself returned, never a fresh read.
	if err := exclusiveLockApplyWriteResponse(&model, created); err != nil {
		resp.Diagnostics.AddError("Error creating exclusive lock check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ExclusiveLockResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model exclusiveLockModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ExclusiveLockResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan exclusiveLockModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state exclusiveLockModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	check := expandExclusiveLockFW(&plan)
	updated, err := r.client.PipelinesChecksClientExtras.UpdateCheckConfiguration(r.client.Ctx, pipelineschecksextras.UpdateCheckConfigurationArgs{
		Project: converter.String(plan.ProjectID.ValueString()), Configuration: check, Id: check.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating exclusive lock check", err.Error())
		return
	}
	// As in Create: build the state from the write's own response, not from a read.
	if err := exclusiveLockApplyWriteResponse(&plan, updated); err != nil {
		resp.Diagnostics.AddError("Error updating exclusive lock check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ExclusiveLockResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model exclusiveLockModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()
	if err := r.client.PipelinesChecksClientExtras.DeleteCheckConfiguration(r.client.Ctx, pipelineschecksextras.DeleteCheckConfigurationArgs{
		Project: &projectID, Id: &id,
	}); err != nil {
		// A 404 means the check is already gone, which is what Delete is asked for.
		if !utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Error deleting exclusive lock check", err.Error())
		}
	}
}

func (r *ExclusiveLockResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

func (r *ExclusiveLockResource) readIntoModel(_ context.Context, model *exclusiveLockModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid check ID", err.Error())
		return diags
	}
	projectID := model.ProjectID.ValueString()
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	check, err := r.client.PipelinesChecksClientExtras.GetCheckConfiguration(r.client.Ctx, pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID, Id: &id, Expand: &expand,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			model.ID = types.StringNull()
			return diags
		}
		diags.AddError("Error reading exclusive lock check", err.Error())
		return diags
	}
	if err := flattenExclusiveLockFW(model, check); err != nil {
		diags.AddError("Error reading exclusive lock check", err.Error())
	}
	return diags
}

func expandExclusiveLockFW(model *exclusiveLockModel) *pipelineschecksextras.CheckConfiguration {
	checkID := 0
	if !model.ID.IsNull() && model.ID.ValueString() != "" {
		checkID, _ = strconv.Atoi(model.ID.ValueString()) //nolint:errcheck // ID was written as an integer by the provider; cannot fail
	}
	version := int(model.Version.ValueInt64())
	timeout := int(model.Timeout.ValueInt64())
	if timeout == 0 {
		timeout = exclusiveLockDefaultTimeoutMinutes
	}
	settings := map[string]interface{}{}
	if !model.LockBehavior.IsNull() && !model.LockBehavior.IsUnknown() && model.LockBehavior.ValueString() != "" {
		settings[exclusiveLockSettingLockBehavior] = model.LockBehavior.ValueString()
	}
	check := &pipelineschecksextras.CheckConfiguration{
		Type:     approvalAndCheckType.ExclusiveLock,
		Settings: settings,
		Resource: &pipelineschecksextras.Resource{
			Id: converter.String(model.TargetResourceID.ValueString()), Type: converter.String(model.TargetResourceType.ValueString()),
		},
		Version: &version,
		Timeout: &timeout,
	}
	if checkID != 0 {
		check.Id = &checkID
	}
	return check
}

func flattenExclusiveLockFW(model *exclusiveLockModel, check *pipelineschecksextras.CheckConfiguration) error {
	if check.Id == nil {
		return fmt.Errorf("the service returned a check configuration without an id")
	}
	model.ID = types.StringValue(strconv.Itoa(*check.Id))
	if check.Resource != nil {
		if check.Resource.Id != nil {
			model.TargetResourceID = types.StringValue(*check.Resource.Id)
		}
		if check.Resource.Type != nil {
			model.TargetResourceType = types.StringValue(*check.Resource.Type)
		}
	}
	if check.Timeout != nil {
		model.Timeout = types.Int64Value(int64(*check.Timeout))
	} else {
		model.Timeout = types.Int64Value(exclusiveLockDefaultTimeoutMinutes)
	}
	if check.Version != nil {
		model.Version = types.Int64Value(int64(*check.Version))
	}
	model.LockBehavior = types.StringValue(exclusiveLockBehaviorOrDefault(check))
	exclusiveLockApplyEnvelope(model, exclusiveLockEnvelopeFromCheck(check))
	return nil
}

func readCheckFromAPI(c *client.AggregatedClient, projectID string, checkID int) (*pipelineschecksextras.CheckConfiguration, bool, error) {
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	check, err := c.PipelinesChecksClientExtras.GetCheckConfiguration(c.Ctx, pipelineschecksextras.GetCheckConfigurationArgs{
		Project: &projectID, Id: &checkID, Expand: &expand,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return check, false, nil
}

func settingsAsMap(settings interface{}) (map[string]interface{}, error) {
	b, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
