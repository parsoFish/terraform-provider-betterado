package approvalsandchecks

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

// branchControlUUIDPattern matches a project id.
var branchControlUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// branchControlNotBlankPattern matches a string with at least one non-space character.
var branchControlNotBlankPattern = regexp.MustCompile(`\S`)

// branchControlTargetTypes are the resource types a check can be attached to.
var branchControlTargetTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}

var (
	_ resource.Resource                   = (*BranchControlResource)(nil)
	_ resource.ResourceWithConfigure      = (*BranchControlResource)(nil)
	_ resource.ResourceWithImportState    = (*BranchControlResource)(nil)
	_ resource.ResourceWithValidateConfig = (*BranchControlResource)(nil)
)

type BranchControlResource struct {
	client *client.AggregatedClient
}

func NewBranchControlResource() resource.Resource {
	return &BranchControlResource{}
}

func (r *BranchControlResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_branch_control"
}

func (r *BranchControlResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *BranchControlResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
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
				Validators:    []validator.String{stringvalidator.RegexMatches(branchControlNotBlankPattern, "must not be blank")},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf(branchControlTargetTypes...)},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the resource the check is attached to, as the service reports it.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"check_type_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the check type the service assigned to the configuration.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"display_name": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    staticCheckString("Managed by Terraform"),
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"allowed_branches": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  staticCheckString("*"),
			},
			"verify_branch_protection": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  staticCheckBool(false),
			},
			"ignore_unknown_protection_status": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     staticCheckBool(false),
				Description: "Ignore branches whose protection status is unknown. Only meaningful, and only accepted as `true`, when `verify_branch_protection` is `true`.",
			},
			"linked_variable_group": schema.StringAttribute{
				Optional:    true,
				Description: "The name of a variable group whose variables are available to the check.",
			},
			"retry_interval": schema.Int64Attribute{
				Optional:    true,
				Description: "The time, in minutes, between evaluations of the check.",
			},
			"timeout": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Validators:    []validator.Int64{int64validator.Between(1, branchControlTimeoutMax)},
				PlanModifiers: []planmodifier.Int64{checkUseStateForUnknownInt64Val()},
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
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
				Description: "An error or warning the service reports against the check configuration; null when there is none.",
				Attributes: map[string]schema.Attribute{
					"type":             schema.StringAttribute{Computed: true, Description: "The severity of the issue: `error` or `warning`."},
					"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
					"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
				},
			},
		},
	}
}

// ValidateConfig rejects ignore_unknown_protection_status = true unless branch protection is
// verified: the service only takes the setting then, so it would never read back.
func (r *BranchControlResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var verify, ignore types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("verify_branch_protection"), &verify)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("ignore_unknown_protection_status"), &ignore)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if ignore.IsUnknown() || verify.IsUnknown() || !ignore.ValueBool() || verify.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("ignore_unknown_protection_status"),
		"Invalid ignore_unknown_protection_status",
		"ignore_unknown_protection_status can only be true when verify_branch_protection is true.")
}

func (r *BranchControlResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model branchControlModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check := expandBranchControlFW(&model)
	created, err := r.client.PipelinesChecksClientExtras.AddCheckConfiguration(r.client.Ctx, pipelineschecksextras.AddCheckConfigurationArgs{
		Project: converter.String(model.ProjectID.ValueString()), Configuration: check,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating branch control check", err.Error())
		return
	}
	resp.Diagnostics.Append(r.stateAfterWrite(ctx, &model, created, 1)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *BranchControlResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model branchControlModel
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

func (r *BranchControlResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan branchControlModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state branchControlModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	check := expandBranchControlFW(&plan)
	updated, err := r.client.PipelinesChecksClientExtras.UpdateCheckConfiguration(r.client.Ctx, pipelineschecksextras.UpdateCheckConfigurationArgs{
		Project: converter.String(plan.ProjectID.ValueString()), Configuration: check, Id: check.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating branch control check", err.Error())
		return
	}
	resp.Diagnostics.Append(r.stateAfterWrite(ctx, &plan, updated, int(state.Version.ValueInt64())+1)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BranchControlResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model branchControlModel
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
		// Already gone (removed outside Terraform): the destroy has nothing left to do.
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting branch control check", err.Error())
	}
}

func (r *BranchControlResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

// stateAfterWrite builds the model from the configuration the write returned (or, when that
// is incomplete, from a read that reflects the write; see branchControlAfterWrite).
func (r *BranchControlResource) stateAfterWrite(ctx context.Context, model *branchControlModel, written *pipelineschecksextras.CheckConfiguration, minVersion int) diag.Diagnostics {
	var diags diag.Diagnostics
	check, err := branchControlAfterWrite(ctx, r.client, model.ProjectID.ValueString(), written, minVersion)
	if err != nil {
		diags.AddError("Error reading branch control check after the write", err.Error())
		return diags
	}
	if err := flattenBranchControlFW(model, check); err != nil {
		diags.AddError("Error flattening branch control check", err.Error())
	}
	return diags
}

func (r *BranchControlResource) readIntoModel(_ context.Context, model *branchControlModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid check ID", err.Error())
		return diags
	}
	check, notFound, err := readCheckFromAPI(r.client, model.ProjectID.ValueString(), id)
	if err != nil {
		diags.AddError("Error reading branch control check", err.Error())
		return diags
	}
	if notFound {
		model.ID = types.StringNull()
		return diags
	}
	if err := flattenBranchControlFW(model, check); err != nil {
		diags.AddError("Error flattening branch control check", err.Error())
	}
	return diags
}
