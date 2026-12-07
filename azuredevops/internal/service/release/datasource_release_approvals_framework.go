package release

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSourceWithConfigure      = &releaseApprovalsDataSource{}
	_ datasource.DataSourceWithValidateConfig = &releaseApprovalsDataSource{}
)

const (
	// releaseApprovalsPageSize is the page size requested from the service (its default is 50).
	releaseApprovalsPageSize = 100
	// releaseApprovalsMaxPages bounds the paging loop; a service that never ends the
	// continuation chain is reported instead of looping.
	releaseApprovalsMaxPages = 200
)

// releaseApprovalsDataSource is the data source for betterado_release_approvals.
type releaseApprovalsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseApprovalsDataSource returns the betterado_release_approvals data source.
func NewReleaseApprovalsDataSource() datasource.DataSource {
	return &releaseApprovalsDataSource{}
}

type releaseApprovalsItemModel struct {
	ID                     types.Int64  `tfsdk:"id"`
	ApprovalType           types.String `tfsdk:"approval_type"`
	Status                 types.String `tfsdk:"status"`
	ApproverID             types.String `tfsdk:"approver_id"`
	ApproverName           types.String `tfsdk:"approver_name"`
	ApprovedByID           types.String `tfsdk:"approved_by_id"`
	ApprovedByName         types.String `tfsdk:"approved_by_name"`
	Attempt                types.Int64  `tfsdk:"attempt"`
	Comments               types.String `tfsdk:"comments"`
	Rank                   types.Int64  `tfsdk:"rank"`
	IsAutomated            types.Bool   `tfsdk:"is_automated"`
	Revision               types.Int64  `tfsdk:"revision"`
	CreatedOn              types.String `tfsdk:"created_on"`
	ModifiedOn             types.String `tfsdk:"modified_on"`
	ReleaseID              types.Int64  `tfsdk:"release_id"`
	ReleaseName            types.String `tfsdk:"release_name"`
	ReleaseDefinitionID    types.Int64  `tfsdk:"release_definition_id"`
	ReleaseDefinitionName  types.String `tfsdk:"release_definition_name"`
	ReleaseEnvironmentID   types.Int64  `tfsdk:"release_environment_id"`
	ReleaseEnvironmentName types.String `tfsdk:"release_environment_name"`
}

type releaseApprovalsDataModel struct {
	ID                      types.String                `tfsdk:"id"`
	ProjectID               types.String                `tfsdk:"project_id"`
	StatusFilter            types.String                `tfsdk:"status_filter"`
	TypeFilter              types.String                `tfsdk:"type_filter"`
	AssignedToFilter        types.String                `tfsdk:"assigned_to_filter"`
	ReleaseIDsFilter        []int64                     `tfsdk:"release_ids_filter"`
	QueryOrder              types.String                `tfsdk:"query_order"`
	IncludeMyGroupApprovals types.Bool                  `tfsdk:"include_my_group_approvals"`
	Approvals               []releaseApprovalsItemModel `tfsdk:"approvals"`
}

func (d *releaseApprovalsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_approvals"
}

func (d *releaseApprovalsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	statusValues := []string{"pending", "approved", "rejected", "reassigned", "canceled", "skipped"}
	typeValues := []string{"preDeploy", "postDeploy", "all"}
	orderValues := []string{"descending", "ascending"}
	resp.Schema = schema.Schema{
		Description: "Lists the release approvals of a project (the approval queue), optionally filtered. " +
			"Without status_filter the service returns only pending approvals. Every page is read.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source (the project ID).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"status_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only approvals with this status: " + releaseReadsJoinQuoted(statusValues) + ". The service default is pending.",
				Validators:  []validator.String{stringvalidator.OneOf(statusValues...)},
			},
			"type_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only approvals of this type: " + releaseReadsJoinQuoted(typeValues) + ".",
				Validators:  []validator.String{stringvalidator.OneOf(typeValues...)},
			},
			"assigned_to_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only approvals assigned to this identity (an identity ID or name).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"release_ids_filter": schema.ListAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "Only approvals of these releases.",
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "Order by creation: " + releaseReadsJoinQuoted(orderValues) + ". The service default is descending.",
				Validators:  []validator.String{stringvalidator.OneOf(orderValues...)},
			},
			"include_my_group_approvals": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to include approvals assigned to a group the caller belongs to. The service accepts it only together with release_ids_filter, assigned_to_filter and status_filter = \"pending\".",
			},
			"approvals": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The approvals.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                       schema.Int64Attribute{Computed: true, Description: "The approval ID."},
						"approval_type":            schema.StringAttribute{Computed: true, Description: "preDeploy or postDeploy."},
						"status":                   schema.StringAttribute{Computed: true, Description: "The approval status."},
						"approver_id":              schema.StringAttribute{Computed: true, Description: "The ID of the identity that should approve."},
						"approver_name":            schema.StringAttribute{Computed: true, Description: "The display name of the identity that should approve."},
						"approved_by_id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity that approved."},
						"approved_by_name":         schema.StringAttribute{Computed: true, Description: "The display name of the identity that approved."},
						"attempt":                  schema.Int64Attribute{Computed: true, Description: "The deployment attempt the approval belongs to."},
						"comments":                 schema.StringAttribute{Computed: true, Description: "The approval comments."},
						"rank":                     schema.Int64Attribute{Computed: true, Description: "The order of the approval; equal ranks are parallel."},
						"is_automated":             schema.BoolAttribute{Computed: true, Description: "Whether the approval is automated."},
						"revision":                 schema.Int64Attribute{Computed: true, Description: "The revision number of the approval."},
						"created_on":               schema.StringAttribute{Computed: true, Description: "When the approval was created (RFC3339)."},
						"modified_on":              schema.StringAttribute{Computed: true, Description: "When the approval was last modified (RFC3339)."},
						"release_id":               schema.Int64Attribute{Computed: true, Description: "The ID of the release."},
						"release_name":             schema.StringAttribute{Computed: true, Description: "The name of the release."},
						"release_definition_id":    schema.Int64Attribute{Computed: true, Description: "The ID of the release definition."},
						"release_definition_name":  schema.StringAttribute{Computed: true, Description: "The name of the release definition."},
						"release_environment_id":   schema.Int64Attribute{Computed: true, Description: "The ID of the release environment (stage)."},
						"release_environment_name": schema.StringAttribute{Computed: true, Description: "The name of the release environment (stage)."},
					},
				},
			},
		},
	}
}

// ValidateConfig rejects the combination the service refuses: include_my_group_approvals works only
// together with release_ids_filter, assigned_to_filter and status_filter = "pending".
func (d *releaseApprovalsDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	// Read each attribute as a framework type: at validate time a value that comes from another
	// resource is still unknown, and a plain Go type cannot hold that.
	var includeMyGroup types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("include_my_group_approvals"), &includeMyGroup)...)
	var statusFilter, assignedTo types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("status_filter"), &statusFilter)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("assigned_to_filter"), &assignedTo)...)
	var releaseIDs types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("release_ids_filter"), &releaseIDs)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if includeMyGroup.IsNull() || includeMyGroup.IsUnknown() || !includeMyGroup.ValueBool() {
		return
	}
	// A value that is not known yet is checked when it is.
	if statusFilter.IsUnknown() || assignedTo.IsUnknown() || releaseIDs.IsUnknown() {
		return
	}
	if releaseIDs.IsNull() || len(releaseIDs.Elements()) == 0 || assignedTo.IsNull() || statusFilter.ValueString() != "pending" {
		resp.Diagnostics.AddAttributeError(path.Root("include_my_group_approvals"), "Invalid combination",
			"include_my_group_approvals = true works only together with release_ids_filter, assigned_to_filter and status_filter = \"pending\"; the service refuses any other combination.")
	}
}

func (d *releaseApprovalsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseReadsConfigureClient(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseApprovalsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_approvals data source Read: provider client not configured")
		return
	}

	var model releaseApprovalsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	args := releaseapi.GetApprovalsArgs{Project: &projectID}
	if !model.StatusFilter.IsNull() {
		v := releaseapi.ApprovalStatus(model.StatusFilter.ValueString())
		args.StatusFilter = &v
	}
	if !model.TypeFilter.IsNull() {
		v := releaseapi.ApprovalType(model.TypeFilter.ValueString())
		args.TypeFilter = &v
	}
	if !model.AssignedToFilter.IsNull() {
		v := model.AssignedToFilter.ValueString()
		args.AssignedToFilter = &v
	}
	if len(model.ReleaseIDsFilter) > 0 {
		ids := make([]int, 0, len(model.ReleaseIDsFilter))
		for _, id := range model.ReleaseIDsFilter {
			ids = append(ids, int(id))
		}
		args.ReleaseIdsFilter = &ids
	}
	if !model.QueryOrder.IsNull() {
		v := releaseapi.ReleaseQueryOrder(model.QueryOrder.ValueString())
		args.QueryOrder = &v
	}
	if !model.IncludeMyGroupApprovals.IsNull() {
		v := model.IncludeMyGroupApprovals.ValueBool()
		args.IncludeMyGroupApprovals = &v
	}

	approvals, err := d.readAllApprovals(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release approvals (project: %s): %+v", projectID, err))
		return
	}

	model.ID = releaseReadsStringValue(projectID)
	model.Approvals = flattenReleaseApprovals(approvals)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readAllApprovals follows the continuation token until the service stops returning one.
func (d *releaseApprovalsDataSource) readAllApprovals(ctx context.Context, args releaseapi.GetApprovalsArgs) ([]releaseapi.ReleaseApproval, error) {
	top := releaseApprovalsPageSize
	args.Top = &top
	all := make([]releaseapi.ReleaseApproval, 0)
	for page := 0; page < releaseApprovalsMaxPages; page++ {
		got, err := d.client.ReleaseClient.GetApprovals(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, got.Value...)
		if got.ContinuationToken == "" {
			return all, nil
		}
		next, err := strconv.Atoi(got.ContinuationToken)
		if err != nil {
			return nil, fmt.Errorf("the service returned a continuation token %q that is not a number: %w", got.ContinuationToken, err)
		}
		if args.ContinuationToken != nil && *args.ContinuationToken == next {
			return nil, fmt.Errorf("the service returned the continuation token %d twice", next)
		}
		args.ContinuationToken = &next
	}
	return nil, fmt.Errorf("more than %d pages of approvals; narrow the filters", releaseApprovalsMaxPages)
}

func flattenReleaseApprovals(in []releaseapi.ReleaseApproval) []releaseApprovalsItemModel {
	out := make([]releaseApprovalsItemModel, 0, len(in))
	for _, a := range in {
		item := releaseApprovalsItemModel{
			ID:                     releaseReadsInt64(a.Id),
			ApprovalType:           types.StringNull(),
			Status:                 types.StringNull(),
			Attempt:                releaseReadsInt64(a.Attempt),
			Comments:               releaseReadsStringPtr(a.Comments),
			Rank:                   releaseReadsInt64(a.Rank),
			IsAutomated:            releaseReadsBoolPtr(a.IsAutomated),
			Revision:               releaseReadsInt64(a.Revision),
			CreatedOn:              releaseReadsTime(a.CreatedOn),
			ModifiedOn:             releaseReadsTime(a.ModifiedOn),
			ReleaseID:              types.Int64Null(),
			ReleaseName:            types.StringNull(),
			ReleaseDefinitionID:    types.Int64Null(),
			ReleaseDefinitionName:  types.StringNull(),
			ReleaseEnvironmentID:   types.Int64Null(),
			ReleaseEnvironmentName: types.StringNull(),
		}
		if a.ApprovalType != nil {
			item.ApprovalType = types.StringValue(string(*a.ApprovalType))
		}
		if a.Status != nil {
			item.Status = types.StringValue(string(*a.Status))
		}
		item.ApproverID, item.ApproverName = releaseReadsIdentity(a.Approver)
		item.ApprovedByID, item.ApprovedByName = releaseReadsIdentity(a.ApprovedBy)
		if a.Release != nil {
			item.ReleaseID, item.ReleaseName = releaseReadsInt64(a.Release.Id), releaseReadsStringPtr(a.Release.Name)
		}
		if a.ReleaseDefinition != nil {
			item.ReleaseDefinitionID, item.ReleaseDefinitionName = releaseReadsInt64(a.ReleaseDefinition.Id), releaseReadsStringPtr(a.ReleaseDefinition.Name)
		}
		if a.ReleaseEnvironment != nil {
			item.ReleaseEnvironmentID, item.ReleaseEnvironmentName = releaseReadsInt64(a.ReleaseEnvironment.Id), releaseReadsStringPtr(a.ReleaseEnvironment.Name)
		}
		out = append(out, item)
	}
	return out
}
