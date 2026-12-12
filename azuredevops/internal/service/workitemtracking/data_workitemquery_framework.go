package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*WorkItemQueryDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*WorkItemQueryDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*WorkItemQueryDataSource)(nil)
)

// WorkItemQueryDataSource is the data source for betterado_workitemquery.
type WorkItemQueryDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueryDataSource returns a new datasource.DataSource for betterado_workitemquery.
func NewWorkItemQueryDataSource() datasource.DataSource {
	return &WorkItemQueryDataSource{}
}

// workItemQueryDataModel is the state model of the betterado_workitemquery data source.
type workItemQueryDataModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Path             types.String `tfsdk:"path"`
	Name             types.String `tfsdk:"name"`
	Wiql             types.String `tfsdk:"wiql"`
	IsPublic         types.Bool   `tfsdk:"is_public"`
	Columns          types.List   `tfsdk:"columns"`
	SortColumns      types.List   `tfsdk:"sort_columns"`
	QueryType        types.String `tfsdk:"query_type"`
	RecursionOption  types.String `tfsdk:"query_recursion_option"`
	FilterOptions    types.String `tfsdk:"filter_options"`
	Clauses          types.String `tfsdk:"clauses"`
	LinkClauses      types.String `tfsdk:"link_clauses"`
	SourceClauses    types.String `tfsdk:"source_clauses"`
	TargetClauses    types.String `tfsdk:"target_clauses"`
	IsInvalidSyntax  types.Bool   `tfsdk:"is_invalid_syntax"`
	CreatedBy        types.String `tfsdk:"created_by"`
	CreatedDate      types.String `tfsdk:"created_date"`
	LastModifiedBy   types.String `tfsdk:"last_modified_by"`
	LastModifiedDate types.String `tfsdk:"last_modified_date"`
	LastExecutedBy   types.String `tfsdk:"last_executed_by"`
	LastExecutedDate types.String `tfsdk:"last_executed_date"`
}

func (d *WorkItemQueryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemquery"
}

func (d *WorkItemQueryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a work item query of an Azure DevOps project by id or by path, for example a shared query created in the portal.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the query. Exactly one of `id` and `path` is required.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The full path of the query, for example `Shared Queries/Team/Open bugs`. Exactly one of `id` and `path` is required.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"name":      schema.StringAttribute{Computed: true, Description: "The name of the query."},
			"wiql":      schema.StringAttribute{Computed: true, Description: "The WIQL text of the query."},
			"is_public": schema.BoolAttribute{Computed: true, Description: "Whether the query is public."},
			"columns": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The reference names of the result columns.",
			},
			"sort_columns": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The sort order of the result.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"field":      schema.StringAttribute{Computed: true, Description: "The reference name of the field to sort by."},
						"descending": schema.BoolAttribute{Computed: true, Description: "Whether the sort is descending."},
					},
				},
			},
			"query_type":             schema.StringAttribute{Computed: true, Description: "The query type: `flat`, `oneHop` or `tree`."},
			"query_recursion_option": schema.StringAttribute{Computed: true, Description: "The recursion option of a tree query: `parentFirst` or `childFirst`."},
			"filter_options":         schema.StringAttribute{Computed: true, Description: "The link query mode, for example `workItems`."},
			"clauses":                schema.StringAttribute{Computed: true, Description: "The clause tree of a flat query, as JSON."},
			"link_clauses":           schema.StringAttribute{Computed: true, Description: "The link clause tree of a link query, as JSON."},
			"source_clauses":         schema.StringAttribute{Computed: true, Description: "The source clause tree of a link query, as JSON."},
			"target_clauses":         schema.StringAttribute{Computed: true, Description: "The target clause tree of a link query, as JSON."},
			"is_invalid_syntax":      schema.BoolAttribute{Computed: true, Description: "Whether the service flags the WIQL as invalid."},
			"created_by":             schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the query."},
			"created_date":           schema.StringAttribute{Computed: true, Description: "When the query was created (RFC 3339)."},
			"last_modified_by":       schema.StringAttribute{Computed: true, Description: "The display name of the identity that last modified the query."},
			"last_modified_date":     schema.StringAttribute{Computed: true, Description: "When the query was last modified (RFC 3339)."},
			"last_executed_by":       schema.StringAttribute{Computed: true, Description: "The display name of the identity that last ran the query."},
			"last_executed_date":     schema.StringAttribute{Computed: true, Description: "When the query last ran (RFC 3339)."},
		},
	}
}

func (d *WorkItemQueryDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("path")),
	}
}

func (d *WorkItemQueryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *WorkItemQueryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemquery data source Read: provider client not configured")
		return
	}
	var model workItemQueryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	ref := model.ID.ValueString()
	if !workItemQueryKnown(model.ID) {
		ref = model.Path.ValueString()
	}
	if ref == "" {
		resp.Diagnostics.AddError("Missing query reference", "One of `id` or `path` must be set.")
		return
	}

	q, err := d.client.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   &ref,
		Expand:  converter.ToPtr(workitemtracking.QueryExpandValues.All),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Work item query not found", fmt.Sprintf("No query %q in project %s.", ref, projectID))
			return
		}
		resp.Diagnostics.AddError("Error reading work item query", fmt.Sprintf("GetQuery(%s): %v", ref, err))
		return
	}
	if q == nil || q.Id == nil {
		resp.Diagnostics.AddError("Error reading work item query", fmt.Sprintf("GetQuery(%s) returned no query", ref))
		return
	}
	if q.IsFolder != nil && *q.IsFolder {
		resp.Diagnostics.AddError("Unexpected query type", fmt.Sprintf("%q is a folder, expected a query", ref))
		return
	}

	v, err := workItemQueryViewOf(q)
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item query", err.Error())
		return
	}
	model.ID = v.ID
	model.Path = v.Path
	model.Name = v.Name
	model.Wiql = v.Wiql
	model.IsPublic = v.IsPublic
	model.Columns = v.Columns
	model.SortColumns = v.SortColumns
	model.QueryType = v.QueryType
	model.RecursionOption = v.RecursionOption
	model.FilterOptions = v.FilterOptions
	model.Clauses = v.Clauses
	model.LinkClauses = v.LinkClauses
	model.SourceClauses = v.SourceClauses
	model.TargetClauses = v.TargetClauses
	model.IsInvalidSyntax = v.IsInvalidSyntax
	model.CreatedBy = v.CreatedBy
	model.CreatedDate = v.CreatedDate
	model.LastModifiedBy = v.LastModifiedBy
	model.LastModifiedDate = v.LastModifiedDate
	model.LastExecutedBy = v.LastExecutedBy
	model.LastExecutedDate = v.LastExecutedDate
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
