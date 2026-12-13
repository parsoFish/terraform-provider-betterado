package pipelinesapproval

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = (*PipelineApprovalDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PipelineApprovalDataSource)(nil)
)

// PipelineApprovalDataSource is the terraform-plugin-framework data source for
// betterado_pipeline_approval: one approval, read by its ID.
type PipelineApprovalDataSource struct {
	client *client.AggregatedClient
}

// NewPipelineApprovalDataSource returns a new datasource.DataSource for betterado_pipeline_approval.
func NewPipelineApprovalDataSource() datasource.DataSource {
	return &PipelineApprovalDataSource{}
}

// pipelineApprovalDataModel is the tfsdk model of betterado_pipeline_approval (data source).
type pipelineApprovalDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ApprovalID           types.String `tfsdk:"approval_id"`
	Status               types.String `tfsdk:"status"`
	Comment              types.String `tfsdk:"comment"`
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

func (d *PipelineApprovalDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_pipeline_approval"
}

func pipelineApprovalDataString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

func pipelineApprovalDataIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, MarkdownDescription: "The identity ID."},
		"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "The identity display name."},
		"unique_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "The identity unique name."},
	}
}

func pipelineApprovalDataIdentity(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes:          pipelineApprovalDataIdentityAttributes(),
	}
}

func (d *PipelineApprovalDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one Azure DevOps pipeline approval by its ID: its status, its steps and the pipeline run it belongs to.",
		Attributes: map[string]schema.Attribute{
			"id":               pipelineApprovalDataString("The approval ID (same as `approval_id`)."),
			"project_id":       schema.StringAttribute{Required: true, MarkdownDescription: "The ID or name of the project."},
			"approval_id":      schema.StringAttribute{Required: true, Validators: []validator.String{validate.UUIDString()}, MarkdownDescription: "UUID of the approval."},
			"status":           pipelineApprovalDataString("The overall status of the approval."),
			"comment":          pipelineApprovalDataString("The comment recorded with the decision, when a step carries one."),
			"created_on":       pipelineApprovalDataString("When the approval was created (RFC 3339)."),
			"last_modified_on": pipelineApprovalDataString("When the approval was last modified (RFC 3339)."),
			"execution_order":  pipelineApprovalDataString("The order the approvers act in: `anyOrder` or `inSequence`."),
			"min_required_approvers": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "How many approvers must approve for the approval to be approved.",
			},
			"instructions": pipelineApprovalDataString("The instructions shown to the approvers."),
			"permissions":  pipelineApprovalDataString("What the calling identity may do with the approval."),
			"blocked_approvers": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The identities that may not approve.",
				NestedObject:        schema.NestedAttributeObject{Attributes: pipelineApprovalDataIdentityAttributes()},
			},
			"pipeline": schema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The pipeline run the approval belongs to.",
				Attributes: map[string]schema.Attribute{
					"id":       pipelineApprovalDataString("The pipeline ID."),
					"name":     pipelineApprovalDataString("The pipeline name."),
					"run_id":   schema.Int64Attribute{Computed: true, MarkdownDescription: "The ID of the run."},
					"run_name": pipelineApprovalDataString("The name of the run."),
				},
			},
			"steps": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The approval steps, one per approver.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"order":             schema.Int64Attribute{Computed: true, MarkdownDescription: "The order in which the approvers may act."},
						"status":            pipelineApprovalDataString("The status of this step."),
						"comment":           pipelineApprovalDataString("The comment recorded on this step."),
						"permissions":       pipelineApprovalDataString("What the calling identity may do with this step."),
						"initiated_on":      pipelineApprovalDataString("When the step was initiated (RFC 3339)."),
						"last_modified_on":  pipelineApprovalDataString("When the step was last modified (RFC 3339)."),
						"deferred_to":       pipelineApprovalDataString("The date the step is deferred to (RFC 3339), when it is."),
						"actual_approver":   pipelineApprovalDataIdentity("The identity that acted on the step."),
						"assigned_approver": pipelineApprovalDataIdentity("The identity assigned to act on the step."),
						"last_modified_by":  pipelineApprovalDataIdentity("The identity that last modified the step."),
						"history": schema.ListNestedAttribute{
							Computed:            true,
							MarkdownDescription: "The history of the step: each assignment and comment.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"assigned_to": pipelineApprovalDataIdentity("The identity the step was assigned to."),
									"comment":     pipelineApprovalDataString("The comment recorded with the history entry."),
									"created_by":  pipelineApprovalDataIdentity("The identity that created the history entry."),
									"created_on":  pipelineApprovalDataString("When the history entry was created (RFC 3339)."),
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *PipelineApprovalDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *PipelineApprovalDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_pipeline_approval data source Read: provider client not configured")
		return
	}
	var model pipelineApprovalDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	approvalID, err := uuid.Parse(model.ApprovalID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid approval_id", fmt.Sprintf("approval_id must be a valid UUID: %s", err))
		return
	}
	project := model.ProjectID.ValueString()
	approval, err := pipelineApprovalGet(ctx, d.client, project, approvalID)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Approval not found", fmt.Sprintf("no approval %s in project %q", approvalID, project))
			return
		}
		resp.Diagnostics.AddError("Error reading approval", err.Error())
		return
	}
	server, diags := pipelineApprovalFlatten(approval)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(approvalID.String())
	model.Status = server.OverallStatus
	model.Comment = pipelineApprovalResolveComment(types.StringNull(), server.OverallStatus, approval)
	model.CreatedOn = server.CreatedOn
	model.LastModifiedOn = server.LastModifiedOn
	model.ExecutionOrder = server.ExecutionOrder
	model.MinRequiredApprovers = server.MinRequiredApprovers
	model.Instructions = server.Instructions
	model.Permissions = server.Permissions
	model.BlockedApprovers = server.BlockedApprovers
	model.Pipeline = server.Pipeline
	model.Steps = server.Steps
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
