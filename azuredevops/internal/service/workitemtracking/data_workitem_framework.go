package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemDataSource)(nil)
)

var workItemIDRegexp = regexp.MustCompile(`^[1-9][0-9]*$`)

// WorkItemDataSource is the framework data source for betterado_workitem.
type WorkItemDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemDataSource returns a new framework data source for betterado_workitem.
func NewWorkItemDataSource() datasource.DataSource {
	return &WorkItemDataSource{}
}

// workItemDataModel is the tfsdk model of the data source: the readable attributes of
// the resource, none of its write-only settings.
type workItemDataModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	Title             types.String `tfsdk:"title"`
	Type              types.String `tfsdk:"type"`
	State             types.String `tfsdk:"state"`
	Description       types.String `tfsdk:"description"`
	AreaPath          types.String `tfsdk:"area_path"`
	IterationPath     types.String `tfsdk:"iteration_path"`
	AssignedTo        types.String `tfsdk:"assigned_to"`
	Tags              types.Set    `tfsdk:"tags"`
	ParentID          types.Int64  `tfsdk:"parent_id"`
	URL               types.String `tfsdk:"url"`
	Relations         types.List   `tfsdk:"relations"`
	BoardColumn       types.String `tfsdk:"board_column"`
	BoardLane         types.String `tfsdk:"board_lane"`
	BoardColumnDone   types.Bool   `tfsdk:"board_column_done"`
	Reason            types.String `tfsdk:"reason"`
	CreatedBy         types.String `tfsdk:"created_by"`
	CreatedDate       types.String `tfsdk:"created_date"`
	ChangedBy         types.String `tfsdk:"changed_by"`
	ChangedDate       types.String `tfsdk:"changed_date"`
	CommentCount      types.Int64  `tfsdk:"comment_count"`
	Rev               types.Int64  `tfsdk:"rev"`
	CommentVersionRef types.Object `tfsdk:"comment_version_ref"`
	Fields            types.Map    `tfsdk:"fields"`
	StateChangeDate   types.String `tfsdk:"state_change_date"`
	RevisedDate       types.String `tfsdk:"revised_date"`
	AuthorizedAs      types.String `tfsdk:"authorized_as"`
	AuthorizedDate    types.String `tfsdk:"authorized_date"`
	Watermark         types.Int64  `tfsdk:"watermark"`
	TeamProject       types.String `tfsdk:"team_project"`
	AreaID            types.Int64  `tfsdk:"area_id"`
	IterationID       types.Int64  `tfsdk:"iteration_id"`
}

func (d *WorkItemDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem"
}

func (d *WorkItemDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read an existing work item by id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the work item.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(workItemIDRegexp, "value must be a work item id (a positive integer)"),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project the work item belongs to.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"title":          computedString("The title."),
			"type":           computedString("The work item type."),
			"state":          computedString("The state."),
			"description":    computedString("The description."),
			"area_path":      computedString("The area path."),
			"iteration_path": computedString("The iteration path."),
			"assigned_to":    computedString("The unique name of the identity the work item is assigned to."),
			"tags": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags.",
			},
			"parent_id": computedInt("The id of the parent work item."),
			"url":       computedString("The URL of the work item."),
			"relations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every link the work item holds.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"rel": schema.StringAttribute{Computed: true},
						"url": schema.StringAttribute{Computed: true},
						"attributes": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The link attributes the service holds.",
						},
					},
				},
			},
			"board_column":      computedString("The board column."),
			"board_lane":        computedString("The board swimlane."),
			"board_column_done": schema.BoolAttribute{Computed: true, Description: "Whether the work item is in the done sub-column."},
			"reason":            computedString("The reason of the last state transition."),
			"created_by":        computedString("The unique name of the identity that created the work item."),
			"created_date":      computedString("When the work item was created."),
			"changed_by":        computedString("The unique name of the identity that last changed the work item."),
			"changed_date":      computedString("When the work item was last changed."),
			"comment_count":     computedInt("The number of comments."),
			"rev":               computedInt("The revision number."),
			"comment_version_ref": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The comment version added in the current revision, when there is one.",
				Attributes: map[string]schema.Attribute{
					"comment_id": schema.Int64Attribute{Computed: true},
					"version":    schema.Int64Attribute{Computed: true},
					"url":        schema.StringAttribute{Computed: true},
				},
			},
			"fields": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every field the service holds for the work item, by reference name.",
			},
			"state_change_date": computedString("When the state last changed."),
			"revised_date":      computedString("When the current revision ends."),
			"authorized_as":     computedString("The unique name of the identity the last change was authorized as."),
			"authorized_date":   computedString("When the current revision was authorized."),
			"watermark":         computedInt("The watermark of the current revision."),
			"team_project":      computedString("The name of the project the work item belongs to."),
			"area_id":           computedInt("The node id of the area path."),
			"iteration_id":      computedInt("The node id of the iteration path."),
		},
	}
}

func (d *WorkItemDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *WorkItemDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg workItemDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.Atoi(cfg.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid work item ID", err.Error())
		return
	}
	project := cfg.ProjectID.ValueString()
	workItem, err := workItemGet(ctx, d.client, project, id)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Work item not found",
				fmt.Sprintf("work item %d does not exist in project %s: %v", id, project, err))
			return
		}
		resp.Diagnostics.AddError("Error reading work item", err.Error())
		return
	}

	m := workItemNullModel()
	m.ID = cfg.ID
	m.ProjectID = cfg.ProjectID
	resp.Diagnostics.Append(workItemApply(ctx, &m, workItem)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, workItemDataModelFrom(m))...)
}

func workItemDataModelFrom(m workItemModel) workItemDataModel {
	return workItemDataModel{
		ID: m.ID, ProjectID: m.ProjectID, Title: m.Title, Type: m.Type, State: m.State,
		Description: m.Description, AreaPath: m.AreaPath, IterationPath: m.IterationPath,
		AssignedTo: m.AssignedTo, Tags: m.Tags, ParentID: m.ParentID, URL: m.URL,
		Relations: m.Relations, BoardColumn: m.BoardColumn, BoardLane: m.BoardLane,
		BoardColumnDone: m.BoardColumnDone, Reason: m.Reason, CreatedBy: m.CreatedBy,
		CreatedDate: m.CreatedDate, ChangedBy: m.ChangedBy, ChangedDate: m.ChangedDate,
		CommentCount: m.CommentCount, Rev: m.Rev, CommentVersionRef: m.CommentVersionRef,
		Fields: m.Fields, StateChangeDate: m.StateChangeDate, RevisedDate: m.RevisedDate,
		AuthorizedAs: m.AuthorizedAs, AuthorizedDate: m.AuthorizedDate, Watermark: m.Watermark,
		TeamProject: m.TeamProject, AreaID: m.AreaID, IterationID: m.IterationID,
	}
}
