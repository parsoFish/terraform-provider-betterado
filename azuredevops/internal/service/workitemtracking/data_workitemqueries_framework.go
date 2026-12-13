package workitemtracking

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemQueriesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemQueriesDataSource)(nil)
)

const (
	witQueriesDefaultDepth  = 1
	witQueriesMaxDepth      = 2
	witQueriesMaxSearchTop  = 200
	witQueriesMaxBatchIDs   = 1000
	witQueriesDefaultExpand = "wiql"
)

// WorkItemQueriesDataSource implements betterado_workitemqueries.
type WorkItemQueriesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemQueriesDataSource returns a new data source for betterado_workitemqueries.
func NewWorkItemQueriesDataSource() datasource.DataSource {
	return &WorkItemQueriesDataSource{}
}

type witQueriesModel struct {
	ID             types.String     `tfsdk:"id"`
	ProjectID      types.String     `tfsdk:"project_id"`
	Depth          types.Int64      `tfsdk:"depth"`
	IncludeDeleted types.Bool       `tfsdk:"include_deleted"`
	Expand         types.String     `tfsdk:"expand"`
	NameFilter     types.String     `tfsdk:"name_filter"`
	Top            types.Int64      `tfsdk:"top"`
	IDs            types.Set        `tfsdk:"ids"`
	Queries        []witQueriesItem `tfsdk:"queries"`
}

type witQueriesItem struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Path             types.String `tfsdk:"path"`
	IsFolder         types.Bool   `tfsdk:"is_folder"`
	IsPublic         types.Bool   `tfsdk:"is_public"`
	IsDeleted        types.Bool   `tfsdk:"is_deleted"`
	IsInvalidSyntax  types.Bool   `tfsdk:"is_invalid_syntax"`
	HasChildren      types.Bool   `tfsdk:"has_children"`
	QueryType        types.String `tfsdk:"query_type"`
	Wiql             types.String `tfsdk:"wiql"`
	CreatedBy        types.String `tfsdk:"created_by"`
	CreatedDate      types.String `tfsdk:"created_date"`
	LastModifiedBy   types.String `tfsdk:"last_modified_by"`
	LastModifiedDate types.String `tfsdk:"last_modified_date"`
}

func (d *WorkItemQueriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemqueries"
}

func (d *WorkItemQueriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads the work item queries and query folders of a project. Without `name_filter` or `ids` it " +
			"lists the query hierarchy, `name_filter` searches the queries by name, and `ids` reads the given queries.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable identifier of this lookup.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"depth": schema.Int64Attribute{
				Optional: true,
				Description: fmt.Sprintf("How many levels of children to return below each root folder, 0 to %d. "+
					"Defaults to %d. Cannot be combined with `name_filter` or `ids`.", witQueriesMaxDepth, witQueriesDefaultDepth),
				Validators: []validator.Int64{
					int64validator.Between(0, witQueriesMaxDepth),
					int64validator.ConflictsWith(path.MatchRoot("name_filter"), path.MatchRoot("ids")),
				},
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to include deleted queries and folders. Cannot be combined with `ids`.",
				Validators: []validator.Bool{
					boolvalidator.ConflictsWith(path.MatchRoot("ids")),
				},
			},
			"expand": schema.StringAttribute{
				Optional: true,
				Description: "What each query carries: `none`, `wiql`, `clauses`, `all` or `minimal`. Defaults to `" +
					witQueriesDefaultExpand + "`, which fills `wiql`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtracking.QueryExpandValues.None),
						string(workitemtracking.QueryExpandValues.Wiql),
						string(workitemtracking.QueryExpandValues.Clauses),
						string(workitemtracking.QueryExpandValues.All),
						string(workitemtracking.QueryExpandValues.Minimal),
					),
				},
			},
			"name_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Text to search the query names for. Cannot be combined with `ids`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
					stringvalidator.ConflictsWith(path.MatchRoot("ids")),
				},
			},
			"top": schema.Int64Attribute{
				Optional: true,
				Description: fmt.Sprintf("The most queries a `name_filter` search returns, 1 to %d (the service default is 50). "+
					"Needs `name_filter`.", witQueriesMaxSearchTop),
				Validators: []validator.Int64{
					int64validator.Between(1, witQueriesMaxSearchTop),
					int64validator.AlsoRequires(path.MatchRoot("name_filter")),
				},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: fmt.Sprintf("The IDs of the queries to read, at most %d. A query that does not exist is an error.", witQueriesMaxBatchIDs),
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, witQueriesMaxBatchIDs),
					setvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"queries": schema.ListNestedAttribute{
				Computed: true,
				Description: "The queries and folders found. A hierarchy listing is flattened depth first: " +
					"a folder is followed by its children, and `path` tells them apart.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                 str("The ID of the query or folder."),
						"name":               str("The name of the query or folder."),
						"path":               str("The path of the query or folder, such as `Shared Queries/Open bugs`."),
						"is_folder":          flag("Whether this is a folder rather than a query."),
						"is_public":          flag("Whether the item is shared (public) rather than private."),
						"is_deleted":         flag("Whether the item is deleted."),
						"is_invalid_syntax":  flag("Whether the WIQL of the query is invalid."),
						"has_children":       flag("Whether the folder has children."),
						"query_type":         str("The type of the query: `flat`, `tree` or `oneHop`. Empty for a folder."),
						"wiql":               str("The WIQL text of the query. Empty unless `expand` asks for it."),
						"created_by":         str("The display name of who created the item."),
						"created_date":       str("When the item was created, in RFC 3339."),
						"last_modified_by":   str("The display name of who last changed the item."),
						"last_modified_date": str("When the item was last changed, in RFC 3339."),
					},
				},
			},
		},
	}
}

func (d *WorkItemQueriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := witReadConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *WorkItemQueriesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemqueries data source Read: provider client not configured")
		return
	}
	var model witQueriesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	expand := workitemtracking.QueryExpand(witQueriesDefaultExpand)
	if !model.Expand.IsNull() && model.Expand.ValueString() != "" {
		expand = workitemtracking.QueryExpand(model.Expand.ValueString())
	}
	includeDeleted := !model.IncludeDeleted.IsNull() && model.IncludeDeleted.ValueBool()

	var (
		found  []workitemtracking.QueryHierarchyItem
		err    error
		idMode string
	)
	switch {
	case !model.IDs.IsNull():
		var ids []uuid.UUID
		ids, err = witQueriesParseIDs(ctx, model.IDs)
		if err == nil {
			idMode = "ids"
			found, err = d.readByIDs(ctx, project, ids, expand)
		}
	case !model.NameFilter.IsNull():
		idMode = "search:" + model.NameFilter.ValueString()
		found, err = d.search(ctx, project, model.NameFilter.ValueString(), model.Top, expand, includeDeleted)
	default:
		idMode = "hierarchy"
		found, err = d.hierarchy(ctx, project, model.Depth, expand, includeDeleted)
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading work item queries of project %s failed: %+v", project, err))
		return
	}

	model.ID = types.StringValue(witReadStableID(project, idMode, string(expand)))
	model.Queries = witQueriesFlatten(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *WorkItemQueriesDataSource) hierarchy(ctx context.Context, project string, depthCfg types.Int64, expand workitemtracking.QueryExpand, includeDeleted bool) ([]workitemtracking.QueryHierarchyItem, error) {
	depth := witQueriesDefaultDepth
	if !depthCfg.IsNull() {
		depth = int(depthCfg.ValueInt64())
	}
	roots, err := d.client.WorkItemTrackingClient.GetQueries(ctx, workitemtracking.GetQueriesArgs{
		Project:        &project,
		Expand:         &expand,
		Depth:          &depth,
		IncludeDeleted: &includeDeleted,
	})
	if err != nil {
		return nil, err
	}
	if roots == nil {
		return nil, nil
	}
	return *roots, nil
}

func (d *WorkItemQueriesDataSource) search(ctx context.Context, project, filter string, topCfg types.Int64, expand workitemtracking.QueryExpand, includeDeleted bool) ([]workitemtracking.QueryHierarchyItem, error) {
	args := workitemtracking.SearchQueriesArgs{
		Project:        &project,
		Filter:         &filter,
		Expand:         &expand,
		IncludeDeleted: &includeDeleted,
	}
	if !topCfg.IsNull() {
		top := int(topCfg.ValueInt64())
		args.Top = &top
	}
	res, err := d.client.WorkItemTrackingClient.SearchQueries(ctx, args)
	if err != nil {
		return nil, err
	}
	if res == nil || res.Value == nil {
		return nil, nil
	}
	return *res.Value, nil
}

func (d *WorkItemQueriesDataSource) readByIDs(ctx context.Context, project string, ids []uuid.UUID, expand workitemtracking.QueryExpand) ([]workitemtracking.QueryHierarchyItem, error) {
	policy := workitemtracking.QueryErrorPolicyValues.Fail
	res, err := d.client.WorkItemTrackingClient.GetQueriesBatch(ctx, workitemtracking.GetQueriesBatchArgs{
		Project: &project,
		QueryGetRequest: &workitemtracking.QueryBatchGetRequest{
			Expand:      &expand,
			ErrorPolicy: &policy,
			Ids:         &ids,
		},
	})
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	return *res, nil
}

// witQueriesParseIDs reads the configured ids set as UUIDs.
func witQueriesParseIDs(ctx context.Context, set types.Set) ([]uuid.UUID, error) {
	var raw []string
	if diags := set.ElementsAs(ctx, &raw, false); diags.HasError() {
		return nil, fmt.Errorf("reading ids: %s", diags.Errors()[0].Detail())
	}
	ids := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("invalid query id %q: %w", s, err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// witQueriesFlatten walks the query items depth first and returns every
// item, each folder followed by its descendants.
func witQueriesFlatten(roots []workitemtracking.QueryHierarchyItem) []witQueriesItem {
	items := []witQueriesItem{}
	var walk func(q workitemtracking.QueryHierarchyItem)
	walk = func(q workitemtracking.QueryHierarchyItem) {
		items = append(items, witQueriesItemFrom(q))
		if q.Children != nil {
			for _, c := range *q.Children {
				walk(c)
			}
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return items
}

func witQueriesItemFrom(q workitemtracking.QueryHierarchyItem) witQueriesItem {
	item := witQueriesItem{
		ID:               types.StringValue(""),
		Name:             types.StringValue(witReadString(q.Name)),
		Path:             types.StringValue(witReadString(q.Path)),
		IsFolder:         types.BoolValue(witReadBool(q.IsFolder)),
		IsPublic:         types.BoolValue(witReadBool(q.IsPublic)),
		IsDeleted:        types.BoolValue(witReadBool(q.IsDeleted)),
		IsInvalidSyntax:  types.BoolValue(witReadBool(q.IsInvalidSyntax)),
		HasChildren:      types.BoolValue(witReadBool(q.HasChildren)),
		QueryType:        types.StringValue(""),
		Wiql:             types.StringValue(witReadString(q.Wiql)),
		CreatedBy:        types.StringValue(""),
		CreatedDate:      types.StringValue(""),
		LastModifiedBy:   types.StringValue(""),
		LastModifiedDate: types.StringValue(""),
	}
	if q.Id != nil {
		item.ID = types.StringValue(q.Id.String())
	}
	if q.QueryType != nil {
		item.QueryType = types.StringValue(string(*q.QueryType))
	}
	if q.CreatedBy != nil {
		item.CreatedBy = types.StringValue(witReadString(q.CreatedBy.DisplayName))
	}
	if q.LastModifiedBy != nil {
		item.LastModifiedBy = types.StringValue(witReadString(q.LastModifiedBy.DisplayName))
	}
	if q.CreatedDate != nil {
		item.CreatedDate = types.StringValue(q.CreatedDate.Time.UTC().Format(time.RFC3339))
	}
	if q.LastModifiedDate != nil {
		item.LastModifiedDate = types.StringValue(q.LastModifiedDate.Time.UTC().Format(time.RFC3339))
	}
	return item
}
