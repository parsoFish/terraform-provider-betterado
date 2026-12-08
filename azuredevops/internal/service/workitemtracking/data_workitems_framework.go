package workitemtracking

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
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
	_ datasource.DataSource                     = (*WorkItemsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*WorkItemsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*WorkItemsDataSource)(nil)
)

const (
	// witItemsBatchSize is the most work items one batch request may ask for.
	witItemsBatchSize = 200
	// witItemsMaxTop is the most results a WIQL query may return.
	witItemsMaxTop = 20000
)

// WorkItemsDataSource implements betterado_workitems.
type WorkItemsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemsDataSource returns a new data source for betterado_workitems.
func NewWorkItemsDataSource() datasource.DataSource {
	return &WorkItemsDataSource{}
}

type witItemsModel struct {
	ID          types.String  `tfsdk:"id"`
	ProjectID   types.String  `tfsdk:"project_id"`
	IDs         types.Set     `tfsdk:"ids"`
	Wiql        types.String  `tfsdk:"wiql"`
	QueryID     types.String  `tfsdk:"query_id"`
	Top         types.Int64   `tfsdk:"top"`
	Fields      types.Set     `tfsdk:"fields"`
	Expand      types.String  `tfsdk:"expand"`
	ErrorPolicy types.String  `tfsdk:"error_policy"`
	WorkItemIDs []int64       `tfsdk:"work_item_ids"`
	WorkItems   []witItemsRow `tfsdk:"work_items"`
}

type witItemsRow struct {
	ID        types.Int64          `tfsdk:"id"`
	Rev       types.Int64          `tfsdk:"rev"`
	URL       types.String         `tfsdk:"url"`
	Fields    map[string]string    `tfsdk:"fields"`
	Relations []witItemsRelationTf `tfsdk:"relations"`
}

type witItemsRelationTf struct {
	Rel types.String `tfsdk:"rel"`
	URL types.String `tfsdk:"url"`
}

func (d *WorkItemsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitems"
}

func (d *WorkItemsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("ids"),
			path.MatchRoot("wiql"),
			path.MatchRoot("query_id"),
		),
	}
}

func (d *WorkItemsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads work items, chosen by their IDs, by a WIQL query or by a saved query. " +
			"Exactly one of `ids`, `wiql` and `query_id` is required.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable identifier of this lookup.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project. Needed with `query_id`; with `wiql` it scopes `@project`.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: fmt.Sprintf("The IDs of the work items to read, at most %d.", witItemsBatchSize),
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, witItemsBatchSize),
					setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
				},
			},
			"wiql": schema.StringAttribute{
				Optional:    true,
				Description: "A WIQL query. The work items it returns are read.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"query_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a saved query. The work items it returns are read. Needs `project_id`.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
					stringvalidator.AlsoRequires(path.MatchRoot("project_id")),
				},
			},
			"top": schema.Int64Attribute{
				Optional: true,
				Description: fmt.Sprintf("The most work items a `wiql` or `query_id` lookup returns, 1 to %d. "+
					"A query that matches more than the service allows is an error without it.", witItemsMaxTop),
				Validators: []validator.Int64{
					int64validator.Between(1, witItemsMaxTop),
					int64validator.ConflictsWith(path.MatchRoot("ids")),
				},
			},
			"fields": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The reference names of the fields to return, such as `System.Title`. All fields when omitted. Cannot be combined with `expand`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ConflictsWith(path.MatchRoot("expand")),
				},
			},
			"expand": schema.StringAttribute{
				Optional:    true,
				Description: "What to include: `none`, `relations`, `fields`, `links` or `all`. Cannot be combined with `fields`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtracking.WorkItemExpandValues.None),
						string(workitemtracking.WorkItemExpandValues.Relations),
						string(workitemtracking.WorkItemExpandValues.Fields),
						string(workitemtracking.WorkItemExpandValues.Links),
						string(workitemtracking.WorkItemExpandValues.All),
					),
				},
			},
			"error_policy": schema.StringAttribute{
				Optional: true,
				Description: "What happens when a work item cannot be read: `fail` (the default) is an error, " +
					"`omit` leaves it out of the result.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtracking.WorkItemErrorPolicyValues.Fail),
						string(workitemtracking.WorkItemErrorPolicyValues.Omit),
					),
				},
			},
			"work_item_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "The IDs of the work items found, in result order (the sort order of a query, ascending for `ids`).",
			},
			"work_items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work items found, in the order of `work_item_ids`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":  schema.Int64Attribute{Computed: true, Description: "The work item ID."},
						"rev": schema.Int64Attribute{Computed: true, Description: "The revision number."},
						"url": schema.StringAttribute{Computed: true, Description: "The REST URL of the work item."},
						"fields": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The field values by reference name. Text and numbers are as the service returns them; identities and other structured values are JSON text.",
						},
						"relations": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The links of the work item. Filled when `expand` is `relations` or `all`.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"rel": schema.StringAttribute{Computed: true, Description: "The relation type."},
									"url": schema.StringAttribute{Computed: true, Description: "The URL of what is linked."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := witReadConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *WorkItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitems data source Read: provider client not configured")
		return
	}
	var model witItemsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ids, source, err := d.resolveIDs(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	items, err := d.fetch(ctx, model, ids)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	model.ID = types.StringValue(witReadStableID(model.ProjectID.ValueString(), source, witItemsIDsKey(ids)))
	model.WorkItemIDs = make([]int64, 0, len(items))
	model.WorkItems = make([]witItemsRow, 0, len(items))
	for _, it := range items {
		model.WorkItemIDs = append(model.WorkItemIDs, it.ID.ValueInt64())
		model.WorkItems = append(model.WorkItems, it)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// resolveIDs returns the work item IDs the lookup selects, in result order,
// and a label for the selection mode.
func (d *WorkItemsDataSource) resolveIDs(ctx context.Context, model witItemsModel) ([]int, string, error) {
	project := ""
	if !model.ProjectID.IsNull() {
		project = model.ProjectID.ValueString()
	}
	var top *int
	if !model.Top.IsNull() {
		t := int(model.Top.ValueInt64())
		top = &t
	}

	switch {
	case !model.IDs.IsNull():
		var raw []int64
		if diags := model.IDs.ElementsAs(ctx, &raw, false); diags.HasError() {
			return nil, "", fmt.Errorf("reading ids: %s", diags.Errors()[0].Detail())
		}
		ids := make([]int, 0, len(raw))
		for _, v := range raw {
			ids = append(ids, int(v))
		}
		sort.Ints(ids)
		return ids, "ids", nil

	case !model.Wiql.IsNull():
		q := model.Wiql.ValueString()
		args := workitemtracking.QueryByWiqlArgs{Wiql: &workitemtracking.Wiql{Query: &q}, Top: top}
		if project != "" {
			args.Project = &project
		}
		res, err := d.client.WorkItemTrackingClient.QueryByWiql(d.client.Ctx, args)
		if err != nil {
			return nil, "", fmt.Errorf("running the WIQL query failed: %+v", err)
		}
		return witItemsIDsFromResult(res), "wiql:" + q, nil

	default:
		qid, err := uuid.Parse(model.QueryID.ValueString())
		if err != nil {
			return nil, "", fmt.Errorf("invalid query_id %q: %w", model.QueryID.ValueString(), err)
		}
		args := workitemtracking.QueryByIdArgs{Id: &qid, Top: top}
		if project != "" {
			args.Project = &project
		}
		res, err := d.client.WorkItemTrackingClient.QueryById(d.client.Ctx, args)
		if err != nil {
			return nil, "", fmt.Errorf("running the saved query %s failed: %+v", qid, err)
		}
		return witItemsIDsFromResult(res), "query:" + qid.String(), nil
	}
}

// witItemsIDsFromResult lists the work item IDs of a query result, once each:
// a flat query names them in WorkItems, a link query in WorkItemRelations
// (source then target of each link).
func witItemsIDsFromResult(res *workitemtracking.WorkItemQueryResult) []int {
	ids := []int{}
	if res == nil {
		return ids
	}
	seen := map[int]bool{}
	add := func(ref *workitemtracking.WorkItemReference) {
		if ref == nil || ref.Id == nil || seen[*ref.Id] {
			return
		}
		seen[*ref.Id] = true
		ids = append(ids, *ref.Id)
	}
	if res.WorkItems != nil {
		for i := range *res.WorkItems {
			add(&(*res.WorkItems)[i])
		}
	}
	if res.WorkItemRelations != nil {
		for _, l := range *res.WorkItemRelations {
			add(l.Source)
			add(l.Target)
		}
	}
	return ids
}

func witItemsIDsKey(ids []int) string {
	key := ""
	for _, id := range ids {
		key += strconv.Itoa(id) + ","
	}
	return key
}

// fetch reads the work items in batches of at most witItemsBatchSize and
// returns them in the order of ids; an id the service did not return (policy
// omit) is left out.
func (d *WorkItemsDataSource) fetch(ctx context.Context, model witItemsModel, ids []int) ([]witItemsRow, error) {
	rows := []witItemsRow{}
	if len(ids) == 0 {
		return rows, nil
	}

	var fields *[]string
	if !model.Fields.IsNull() {
		var raw []string
		if diags := model.Fields.ElementsAs(ctx, &raw, false); diags.HasError() {
			return nil, fmt.Errorf("reading fields: %s", diags.Errors()[0].Detail())
		}
		sort.Strings(raw)
		fields = &raw
	}
	var expand *workitemtracking.WorkItemExpand
	if !model.Expand.IsNull() {
		e := workitemtracking.WorkItemExpand(model.Expand.ValueString())
		expand = &e
	}
	var policy *workitemtracking.WorkItemErrorPolicy
	if !model.ErrorPolicy.IsNull() {
		p := workitemtracking.WorkItemErrorPolicy(model.ErrorPolicy.ValueString())
		policy = &p
	}
	var project *string
	if !model.ProjectID.IsNull() {
		p := model.ProjectID.ValueString()
		project = &p
	}

	for start := 0; start < len(ids); start += witItemsBatchSize {
		end := min(start+witItemsBatchSize, len(ids))
		chunk := append([]int(nil), ids[start:end]...)
		got, err := d.client.WorkItemTrackingClient.GetWorkItemsBatch(d.client.Ctx, workitemtracking.GetWorkItemsBatchArgs{
			Project: project,
			WorkItemGetRequest: &workitemtracking.WorkItemBatchGetRequest{
				Ids:         &chunk,
				Fields:      fields,
				Expand:      expand,
				ErrorPolicy: policy,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("reading work items %v failed: %+v", chunk, err)
		}
		byID := map[int]workitemtracking.WorkItem{}
		if got != nil {
			for _, wi := range *got {
				if wi.Id != nil {
					byID[*wi.Id] = wi
				}
			}
		}
		for _, id := range chunk {
			if wi, ok := byID[id]; ok {
				rows = append(rows, witItemsRowFrom(wi))
			}
		}
	}
	return rows, nil
}

func witItemsRowFrom(wi workitemtracking.WorkItem) witItemsRow {
	row := witItemsRow{
		ID:        types.Int64Value(0),
		Rev:       types.Int64Value(0),
		URL:       types.StringValue(witReadString(wi.Url)),
		Fields:    map[string]string{},
		Relations: []witItemsRelationTf{},
	}
	if wi.Id != nil {
		row.ID = types.Int64Value(int64(*wi.Id))
	}
	if wi.Rev != nil {
		row.Rev = types.Int64Value(int64(*wi.Rev))
	}
	if wi.Fields != nil {
		for k, v := range *wi.Fields {
			row.Fields[k] = witReadStringify(v)
		}
	}
	if wi.Relations != nil {
		for _, r := range *wi.Relations {
			row.Relations = append(row.Relations, witItemsRelationTf{
				Rel: types.StringValue(witReadString(r.Rel)),
				URL: types.StringValue(witReadString(r.Url)),
			})
		}
	}
	return row
}
