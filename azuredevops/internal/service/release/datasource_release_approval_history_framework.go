package release

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseinstancereads"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseApprovalHistoryDataSource{}

// releaseApprovalHistoryDataSource is the terraform-plugin-framework data source for
// betterado_release_approval_history: the attempts of one release approval step.
type releaseApprovalHistoryDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseApprovalHistoryDataSource returns a new framework data source for betterado_release_approval_history.
func NewReleaseApprovalHistoryDataSource() datasource.DataSource {
	return &releaseApprovalHistoryDataSource{}
}

// releaseApprovalHistoryItem is one element of the history list.
type releaseApprovalHistoryItem struct {
	Revision   types.Int64  `tfsdk:"revision"`
	Approver   types.String `tfsdk:"approver"`
	ChangedBy  types.String `tfsdk:"changed_by"`
	Comments   types.String `tfsdk:"comments"`
	CreatedOn  types.String `tfsdk:"created_on"`
	ModifiedOn types.String `tfsdk:"modified_on"`
}

// releaseApprovalHistoryDataModel is the tfsdk model for the data source.
type releaseApprovalHistoryDataModel struct {
	ID             types.String                 `tfsdk:"id"`
	ProjectID      types.String                 `tfsdk:"project_id"`
	ApprovalStepID types.Int64                  `tfsdk:"approval_step_id"`
	ApprovalType   types.String                 `tfsdk:"approval_type"`
	Status         types.String                 `tfsdk:"status"`
	Approver       types.String                 `tfsdk:"approver"`
	ApprovedBy     types.String                 `tfsdk:"approved_by"`
	Attempt        types.Int64                  `tfsdk:"attempt"`
	Rank           types.Int64                  `tfsdk:"rank"`
	Revision       types.Int64                  `tfsdk:"revision"`
	IsAutomated    types.Bool                   `tfsdk:"is_automated"`
	Comments       types.String                 `tfsdk:"comments"`
	CreatedOn      types.String                 `tfsdk:"created_on"`
	ModifiedOn     types.String                 `tfsdk:"modified_on"`
	History        []releaseApprovalHistoryItem `tfsdk:"history"`
}

func (d *releaseApprovalHistoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_approval_history"
}

func (d *releaseApprovalHistoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the approval attempt history of a release approval step: the approval record and the approvals associated with it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the release belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"approval_step_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the approval step, as listed in the pre- or post-deployment approvals of a release stage.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"approval_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the approval: `preDeploy`, `postDeploy` or `undefined`.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "The status of the approval, for example `pending`, `approved`, `rejected`, `reassigned` or `undefined`.",
			},
			"approver": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that should approve.",
			},
			"approved_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that approved.",
			},
			"attempt": schema.Int64Attribute{
				Computed:    true,
				Description: "The deployment attempt the approval belongs to.",
			},
			"rank": schema.Int64Attribute{
				Computed:    true,
				Description: "The order of the approval; approvals of the same rank are parallel.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the approval.",
			},
			"is_automated": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the approval is automated.",
			},
			"comments": schema.StringAttribute{
				Computed:    true,
				Description: "The comments of the approval.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the approval was created, in RFC3339 format. Empty when the service reports none.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the approval was last modified, in RFC3339 format. Empty when the service reports none.",
			},
			"history": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The approvals associated with this approval step, oldest first as the service returns them. Empty when the step has no history.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"revision": schema.Int64Attribute{
							Computed:    true,
							Description: "The revision of the history entry.",
						},
						"approver": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the approver.",
						},
						"changed_by": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the identity that changed the approval.",
						},
						"comments": schema.StringAttribute{
							Computed:    true,
							Description: "The comments of the history entry.",
						},
						"created_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the entry was created, in RFC3339 format.",
						},
						"modified_on": schema.StringAttribute{
							Computed:    true,
							Description: "When the entry was last modified, in RFC3339 format.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseApprovalHistoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = c
}

func (d *releaseApprovalHistoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_approval_history data source Read: provider client not configured")
		return
	}

	var model releaseApprovalHistoryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	stepID := int(model.ApprovalStepID.ValueInt64())
	approval, err := d.client.ReleaseInstanceReadsClient.GetApprovalHistory(ctx, releaseinstancereads.GetApprovalHistoryArgs{
		Project:        &projectID,
		ApprovalStepId: &stepID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the history of approval step %d (project: %s): %s", stepID, projectID, err))
		return
	}

	releaseApprovalHistoryFlatten(&model, approval)
	model.ID = types.StringValue(fmt.Sprintf("release-approval-history-%s-%d", projectID, stepID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseApprovalHistoryFlatten maps the API approval record onto the model. Absent values are
// empty or zero, never null, so a re-read produces no diff.
func releaseApprovalHistoryFlatten(model *releaseApprovalHistoryDataModel, approval *releaseapi.ReleaseApproval) {
	model.ApprovalType = types.StringValue("")
	model.Status = types.StringValue("")
	model.Approver = types.StringValue("")
	model.ApprovedBy = types.StringValue("")
	model.Attempt = types.Int64Value(0)
	model.Rank = types.Int64Value(0)
	model.Revision = types.Int64Value(0)
	model.IsAutomated = types.BoolValue(false)
	model.Comments = types.StringValue("")
	model.CreatedOn = types.StringValue("")
	model.ModifiedOn = types.StringValue("")
	model.History = make([]releaseApprovalHistoryItem, 0)
	if approval == nil {
		return
	}
	if approval.ApprovalType != nil {
		model.ApprovalType = types.StringValue(string(*approval.ApprovalType))
	}
	if approval.Status != nil {
		model.Status = types.StringValue(string(*approval.Status))
	}
	model.Approver = types.StringValue(releaseInstanceIdentityName(approval.Approver))
	model.ApprovedBy = types.StringValue(releaseInstanceIdentityName(approval.ApprovedBy))
	if approval.Attempt != nil {
		model.Attempt = types.Int64Value(int64(*approval.Attempt))
	}
	if approval.Rank != nil {
		model.Rank = types.Int64Value(int64(*approval.Rank))
	}
	if approval.Revision != nil {
		model.Revision = types.Int64Value(int64(*approval.Revision))
	}
	if approval.IsAutomated != nil {
		model.IsAutomated = types.BoolValue(*approval.IsAutomated)
	}
	if approval.Comments != nil {
		model.Comments = types.StringValue(*approval.Comments)
	}
	model.CreatedOn = types.StringValue(releaseInstanceTimeString(approval.CreatedOn))
	model.ModifiedOn = types.StringValue(releaseInstanceTimeString(approval.ModifiedOn))
	if approval.History == nil {
		return
	}
	for _, entry := range *approval.History {
		item := releaseApprovalHistoryItem{
			Revision:   types.Int64Value(0),
			Approver:   types.StringValue(releaseInstanceIdentityName(entry.Approver)),
			ChangedBy:  types.StringValue(releaseInstanceIdentityName(entry.ChangedBy)),
			Comments:   types.StringValue(""),
			CreatedOn:  types.StringValue(releaseInstanceTimeString(entry.CreatedOn)),
			ModifiedOn: types.StringValue(releaseInstanceTimeString(entry.ModifiedOn)),
		}
		if entry.Revision != nil {
			item.Revision = types.Int64Value(int64(*entry.Revision))
		}
		if entry.Comments != nil {
			item.Comments = types.StringValue(*entry.Comments)
		}
		model.History = append(model.History, item)
	}
}

// releaseInstanceIdentityName is the display name of an identity reference, or "" when there is none.
func releaseInstanceIdentityName(identity *webapi.IdentityRef) string {
	if identity == nil || identity.DisplayName == nil {
		return ""
	}
	return *identity.DisplayName
}

// releaseInstanceTimeString formats an API time as RFC3339, or "" when the service reports none.
func releaseInstanceTimeString(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.Format(time.RFC3339)
}
