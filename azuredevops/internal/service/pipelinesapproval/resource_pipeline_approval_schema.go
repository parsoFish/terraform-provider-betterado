package pipelinesapproval

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// pipelineApprovalDecisionStatuses are the statuses a configuration may ask for.
var pipelineApprovalDecisionStatuses = []string{"approved", "rejected", "deferred", "pending"}

// pipelineApprovalUUIDPattern is the canonical form of an approval or identity id.
var pipelineApprovalUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// pipelineApprovalRFC3339Validator rejects a string that is not an RFC 3339 date-time.
type pipelineApprovalRFC3339Validator struct{}

var _ validator.String = pipelineApprovalRFC3339Validator{}

func (pipelineApprovalRFC3339Validator) Description(context.Context) string {
	return "value must be an RFC 3339 date-time, for example 2030-01-02T03:04:05Z"
}

func (v pipelineApprovalRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (pipelineApprovalRFC3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid date-time",
			fmt.Sprintf("%q is not an RFC 3339 date-time: %s", req.ConfigValue.ValueString(), err))
	}
}

func pipelineApprovalUUIDValidator(what string) validator.String {
	return validate.UUIDStringCanonical()
}

func pipelineApprovalResourceIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, MarkdownDescription: "The identity ID."},
		"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The identity display name."},
		"unique_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "The identity unique name."},
	}
}

func pipelineApprovalResourceIdentity(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes:          pipelineApprovalResourceIdentityAttributes(),
	}
}

func pipelineApprovalResourceComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

func pipelineApprovalResourceStepSchema() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "The approval steps, one per approver, as the service reports them.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"order":             schema.Int64Attribute{Computed: true, MarkdownDescription: "The order in which the approvers may act."},
				"status":            pipelineApprovalResourceComputedString("The status of this step."),
				"comment":           pipelineApprovalResourceComputedString("The comment recorded on this step."),
				"permissions":       pipelineApprovalResourceComputedString("What the calling identity may do with this step."),
				"initiated_on":      pipelineApprovalResourceComputedString("When the step was initiated (RFC 3339)."),
				"last_modified_on":  pipelineApprovalResourceComputedString("When the step was last modified (RFC 3339)."),
				"deferred_to":       pipelineApprovalResourceComputedString("The date the step is deferred to (RFC 3339), when it is."),
				"actual_approver":   pipelineApprovalResourceIdentity("The identity that acted on the step."),
				"assigned_approver": pipelineApprovalResourceIdentity("The identity assigned to act on the step."),
				"last_modified_by":  pipelineApprovalResourceIdentity("The identity that last modified the step."),
				"history": schema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "The history of the step: each assignment and comment.",
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"assigned_to": pipelineApprovalResourceIdentity("The identity the step was assigned to."),
							"comment":     pipelineApprovalResourceComputedString("The comment recorded with the history entry."),
							"created_by":  pipelineApprovalResourceIdentity("The identity that created the history entry."),
							"created_on":  pipelineApprovalResourceComputedString("When the history entry was created (RFC 3339)."),
						},
					},
				},
			},
		},
	}
}

func pipelineApprovalResourceSchema() schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Records a decision on a pending Azure DevOps pipeline approval: approve it, reject it, " +
			"defer it, or hand it to another approver. The service resolves an approval once, so deleting this " +
			"resource only removes it from Terraform state; the decision stays.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The approval ID (same as `approval_id`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID or name of the project. Changing this forces a new resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"approval_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "UUID of the approval to decide. Changing this forces a new resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{pipelineApprovalUUIDValidator("approval_id")},
			},
			"status": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "The decision to record: `approved`, `rejected` or `deferred` (a deferral also needs `deferred_to`), " +
					"or `pending` to leave the approval undecided while `reassign_to` hands it to another approver. " +
					"The state shows the approval's overall status, except that while other approvers still have to act " +
					"the recorded decision is kept.",
				Validators: []validator.String{stringvalidator.OneOf(pipelineApprovalDecisionStatuses...)},
			},
			"comment": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Comment recorded with the decision. When unset, the comment the service holds for the decision is shown.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"deferred_to": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "RFC 3339 date-time the approval is deferred to; the service accepts a date up to 30 days ahead. " +
					"Required when `status` is `deferred`, and only valid then.",
				Validators: []validator.String{pipelineApprovalRFC3339Validator{}},
			},
			"reassign_to": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of the identity (a user or a group) to reassign the approval to. " +
					"Requires `status = \"pending\"`: a reassignment is not a decision. The service allows it once per approval.",
				Validators: []validator.String{pipelineApprovalUUIDValidator("reassign_to")},
			},
			"assigned_approver": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of the assigned approver whose step the decision is for; " +
					"set it when the calling identity acts through a group the step is assigned to.",
				Validators: []validator.String{pipelineApprovalUUIDValidator("assigned_approver")},
			},
			"created_on":             pipelineApprovalResourceComputedString("When the approval was created (RFC 3339)."),
			"last_modified_on":       pipelineApprovalResourceComputedString("When the approval was last modified (RFC 3339)."),
			"execution_order":        pipelineApprovalResourceComputedString("The order the approvers act in: `anyOrder` or `inSequence`."),
			"min_required_approvers": schema.Int64Attribute{Computed: true, MarkdownDescription: "How many approvers must approve for the approval to be approved."},
			"instructions":           pipelineApprovalResourceComputedString("The instructions shown to the approvers."),
			"permissions":            pipelineApprovalResourceComputedString("What the calling identity may do with the approval."),
			"blocked_approvers": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The identities that may not approve.",
				NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalResourceIdentityAttributes()},
			},
			"pipeline": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The pipeline run the approval belongs to.",
				Attributes: map[string]schema.Attribute{
					"id":       pipelineApprovalResourceComputedString("The pipeline ID."),
					"name":     pipelineApprovalResourceComputedString("The pipeline name."),
					"run_id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "The ID of the run."},
					"run_name": pipelineApprovalResourceComputedString("The name of the run."),
				},
			},
			"steps": pipelineApprovalResourceStepSchema(),
		},
	}
}

// pipelineApprovalModel is the Terraform state model for betterado_pipeline_approval.
type pipelineApprovalModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ApprovalID           types.String `tfsdk:"approval_id"`
	Status               types.String `tfsdk:"status"`
	Comment              types.String `tfsdk:"comment"`
	DeferredTo           types.String `tfsdk:"deferred_to"`
	ReassignTo           types.String `tfsdk:"reassign_to"`
	AssignedApprover     types.String `tfsdk:"assigned_approver"`
	CreatedOn            types.String `tfsdk:"created_on"`
	LastModifiedOn       types.String `tfsdk:"last_modified_on"`
	ExecutionOrder       types.String `tfsdk:"execution_order"`
	MinRequiredApprovers types.Int64  `tfsdk:"min_required_approvers"`
	Instructions         types.String `tfsdk:"instructions"`
	Permissions          types.String `tfsdk:"permissions"`
	BlockedApprovers     types.List   `tfsdk:"blocked_approvers"`
	Pipeline             types.Object `tfsdk:"pipeline"`
	Steps                types.List   `tfsdk:"steps"`
}
