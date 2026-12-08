package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ resource.Resource                = (*ApprovalResource)(nil)
	_ resource.ResourceWithConfigure   = (*ApprovalResource)(nil)
	_ resource.ResourceWithImportState = (*ApprovalResource)(nil)
)

type ApprovalResource struct {
	client *client.AggregatedClient
}

func NewApprovalResource() resource.Resource {
	return &ApprovalResource{}
}

func (r *ApprovalResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_approval"
}

func (r *ApprovalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ApprovalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_id": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{approvalNotBlankValidator()},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf(approvalTargetResourceTypes...)},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"approvers": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"blocked_approvers": schema.ListAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     approvalEmptyStringListDefault{},
				Description: "Ids of the identities (users or groups) that may not approve this check.",
				Validators: []validator.List{
					listvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"execution_order": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     staticCheckString(approvalExecutionOrderAny),
				Description: "How the approvers must approve: `anyOrder` or `inSequence`. Defaults to `anyOrder`.",
				Validators: []validator.String{
					stringvalidator.OneOf(approvalExecutionOrderAny, approvalExecutionOrderInSequence),
				},
			},
			"instructions": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"requester_can_approve": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  staticCheckBool(false),
			},
			"minimum_required_approvers": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkUseStateForUnknownInt64Val()},
			},
			"timeout": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Validators:    []validator.Int64{int64validator.Between(1, approvalDefaultTimeout)},
				PlanModifiers: []planmodifier.Int64{checkUseStateForUnknownInt64Val()},
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
			},
			"target_resource_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the target resource, as the service reports it. Empty when it reports none.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"check_type_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the check type the service assigned (`Approval`).",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that configured the check.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "When the check was configured, as an RFC 3339 timestamp.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the check.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the check was last modified, as an RFC 3339 timestamp.",
			},
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports on the check configuration; null when there is none.",
				Attributes: map[string]schema.Attribute{
					"type":             schema.StringAttribute{Computed: true, Description: "The severity: `error` or `warning`."},
					"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
					"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
				},
			},
		},
	}
}

type approvalModel struct {
	ID                       types.String `tfsdk:"id"`
	ProjectID                types.String `tfsdk:"project_id"`
	TargetResourceID         types.String `tfsdk:"target_resource_id"`
	TargetResourceType       types.String `tfsdk:"target_resource_type"`
	Approvers                types.List   `tfsdk:"approvers"`
	Instructions             types.String `tfsdk:"instructions"`
	RequesterCanApprove      types.Bool   `tfsdk:"requester_can_approve"`
	MinimumRequiredApprovers types.Int64  `tfsdk:"minimum_required_approvers"`
	Timeout                  types.Int64  `tfsdk:"timeout"`
	Version                  types.Int64  `tfsdk:"version"`
	BlockedApprovers         types.List   `tfsdk:"blocked_approvers"`
	ExecutionOrder           types.String `tfsdk:"execution_order"`
	TargetResourceName       types.String `tfsdk:"target_resource_name"`
	CheckTypeName            types.String `tfsdk:"check_type_name"`
	CreatedBy                types.String `tfsdk:"created_by"`
	CreatedOn                types.String `tfsdk:"created_on"`
	ModifiedBy               types.String `tfsdk:"modified_by"`
	ModifiedOn               types.String `tfsdk:"modified_on"`
	Issue                    types.Object `tfsdk:"issue"`
}

func (r *ApprovalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model approvalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, diags := expandApprovalFW(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.PipelinesChecksClientExtras.AddCheckConfiguration(r.client.Ctx, pipelineschecksextras.AddCheckConfigurationArgs{
		Project: converter.String(model.ProjectID.ValueString()), Configuration: check,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating approval check", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating approval check", "the service returned no check configuration id")
		return
	}
	settled, err := r.settleAfterWrite(ctx, model.ProjectID.ValueString(), created, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the approval check after creating it", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenApprovalFW(ctx, &model, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *ApprovalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model approvalModel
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

func (r *ApprovalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan approvalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state approvalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	check, diags := expandApprovalFW(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.client.PipelinesChecksClientExtras.UpdateCheckConfiguration(r.client.Ctx, pipelineschecksextras.UpdateCheckConfigurationArgs{
		Project: converter.String(plan.ProjectID.ValueString()), Configuration: check, Id: check.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating approval check", err.Error())
		return
	}
	priorVersion := int(state.Version.ValueInt64())
	settled, err := r.settleAfterWrite(ctx, plan.ProjectID.ValueString(), updated, &priorVersion)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the approval check after updating it", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenApprovalFW(ctx, &plan, settled)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ApprovalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model approvalModel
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
		if !utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Error deleting approval check", err.Error())
		}
	}
}

func (r *ApprovalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

func (r *ApprovalResource) readIntoModel(ctx context.Context, model *approvalModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid check ID", err.Error())
		return diags
	}
	check, notFound, err := readCheckFromAPI(r.client, model.ProjectID.ValueString(), id)
	if err != nil {
		diags.AddError("Error reading approval check", err.Error())
		return diags
	}
	if notFound {
		model.ID = types.StringNull()
		return diags
	}
	diags.Append(flattenApprovalFW(ctx, model, check)...)
	return diags
}
