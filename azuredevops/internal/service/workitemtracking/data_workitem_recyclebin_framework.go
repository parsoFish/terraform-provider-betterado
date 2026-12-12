package workitemtracking

// data_workitem_recyclebin_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_recyclebin data source: the deleted
// work items of a project that can still be restored.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// workItemRecyclebinBatchSize is how many deleted work items are fetched per
// request; the list endpoint returns only IDs, the detail endpoint takes the
// IDs in the query string.
const workItemRecyclebinBatchSize = 100

var (
	_ datasource.DataSource              = &WorkItemRecyclebinDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemRecyclebinDataSource{}
)

// WorkItemRecyclebinDataSource is the data source for betterado_workitem_recyclebin.
type WorkItemRecyclebinDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemRecyclebinDataSource returns the work item recycle bin data source.
func NewWorkItemRecyclebinDataSource() datasource.DataSource {
	return &WorkItemRecyclebinDataSource{}
}

type workItemRecyclebinModel struct {
	ID         types.String                  `tfsdk:"id"`
	ProjectID  types.String                  `tfsdk:"project_id"`
	WorkItemID types.Int64                   `tfsdk:"work_item_id"`
	Items      []workItemRecyclebinItemModel `tfsdk:"items"`
}

type workItemRecyclebinItemModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Project     types.String `tfsdk:"project"`
	DeletedBy   types.String `tfsdk:"deleted_by"`
	DeletedDate types.String `tfsdk:"deleted_date"`
	URL         types.String `tfsdk:"url"`
	Fields      types.Map    `tfsdk:"fields"`
}

func (d *WorkItemRecyclebinDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_recyclebin"
}

func (d *WorkItemRecyclebinDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the deleted work items of a project (its recycle bin), or one deleted work item with its last field values.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: `<project_id>` for the whole recycle bin, `<project_id>/<work_item_id>` for one item.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace")},
			},
			"work_item_id": schema.Int64Attribute{
				Optional:    true,
				Description: "ID of one deleted work item. When set, `items` holds only that item and its `fields` are populated.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The deleted work items, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the deleted work item.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The title of the deleted work item.",
						},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "The work item type of the deleted work item.",
						},
						"project": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the project the work item belonged to.",
						},
						"deleted_by": schema.StringAttribute{
							Computed:    true,
							Description: "The identity that deleted the work item.",
						},
						"deleted_date": schema.StringAttribute{
							Computed:    true,
							Description: "When the work item was deleted, as the service reports it.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the deleted work item.",
						},
						"fields": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The field values the work item had when it was deleted; non-string values are JSON encoded. Only populated when `work_item_id` is set.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemRecyclebinDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemRecyclebinDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_recyclebin data source Read: provider client not configured")
		return
	}

	var model workItemRecyclebinModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := strings.TrimSpace(model.ProjectID.ValueString())
	var (
		items []workItemRecyclebinItemModel
		err   error
	)
	if model.WorkItemID.IsNull() {
		items, err = d.readAll(ctx, project)
		model.ID = types.StringValue(project)
	} else {
		var item workItemRecyclebinItemModel
		item, err = d.readOne(ctx, project, int(model.WorkItemID.ValueInt64()))
		items = []workItemRecyclebinItemModel{item}
		model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, model.WorkItemID.ValueInt64()))
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	model.Items = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readAll lists the recycle bin: the shallow list gives the IDs, the detail
// endpoint is then asked for them in batches.
func (d *WorkItemRecyclebinDataSource) readAll(ctx context.Context, project string) ([]workItemRecyclebinItemModel, error) {
	refs, err := d.client.WorkItemTrackingClient.GetDeletedWorkItemShallowReferences(ctx,
		workitemtracking.GetDeletedWorkItemShallowReferencesArgs{Project: &project})
	if err != nil {
		return nil, fmt.Errorf("listing the recycle bin of project %q: %+v", project, err)
	}

	ids := []int{}
	if refs != nil {
		for _, ref := range *refs {
			if ref.Id != nil {
				ids = append(ids, *ref.Id)
			}
		}
	}

	items := make([]workItemRecyclebinItemModel, 0, len(ids))
	for start := 0; start < len(ids); start += workItemRecyclebinBatchSize {
		batch := ids[start:min(start+workItemRecyclebinBatchSize, len(ids))]
		details, err := d.client.WorkItemTrackingClient.GetDeletedWorkItems(ctx,
			workitemtracking.GetDeletedWorkItemsArgs{Project: &project, Ids: &batch})
		if err != nil {
			return nil, fmt.Errorf("reading deleted work items of project %q: %+v", project, err)
		}
		if details == nil {
			continue
		}
		for _, detail := range *details {
			// An item destroyed between the list and the detail call is gone, not an error.
			if detail.Code != nil && *detail.Code == http.StatusNotFound {
				continue
			}
			if detail.Code != nil && *detail.Code != http.StatusOK {
				id := 0
				if detail.Id != nil {
					id = *detail.Id
				}
				msg := ""
				if detail.Message != nil {
					msg = *detail.Message
				}
				return nil, fmt.Errorf("reading deleted work item %d of project %q: status %d: %s", id, project, *detail.Code, msg)
			}
			items = append(items, workItemRecyclebinItemModel{
				ID:          workItemRecyclebinInt64(detail.Id),
				Name:        witCatalogString(detail.Name),
				Type:        witCatalogString(detail.Type),
				Project:     witCatalogString(detail.Project),
				DeletedBy:   witCatalogString(detail.DeletedBy),
				DeletedDate: witCatalogString(detail.DeletedDate),
				URL:         witCatalogString(detail.Url),
				Fields:      types.MapNull(types.StringType),
			})
		}
	}
	return items, nil
}

// readOne reads a single deleted work item, with the fields it had.
func (d *WorkItemRecyclebinDataSource) readOne(ctx context.Context, project string, id int) (workItemRecyclebinItemModel, error) {
	deleted, err := d.client.WorkItemTrackingClient.GetDeletedWorkItem(ctx,
		workitemtracking.GetDeletedWorkItemArgs{Project: &project, Id: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return workItemRecyclebinItemModel{}, fmt.Errorf("work item %d is not in the recycle bin of project %q: %+v", id, project, err)
		}
		return workItemRecyclebinItemModel{}, fmt.Errorf("reading deleted work item %d of project %q: %+v", id, project, err)
	}
	if deleted == nil {
		return workItemRecyclebinItemModel{}, fmt.Errorf("the service returned no deleted work item %d in project %q", id, project)
	}

	fields := types.MapNull(types.StringType)
	if deleted.Resource != nil && deleted.Resource.Fields != nil {
		values := make(map[string]attr.Value, len(*deleted.Resource.Fields))
		for key, value := range *deleted.Resource.Fields {
			text, err := workItemRecyclebinFieldText(value)
			if err != nil {
				return workItemRecyclebinItemModel{}, fmt.Errorf("deleted work item %d, field %q: %w", id, key, err)
			}
			values[key] = types.StringValue(text)
		}
		var diags diag.Diagnostics
		if fields, diags = types.MapValue(types.StringType, values); diags.HasError() {
			return workItemRecyclebinItemModel{}, fmt.Errorf("deleted work item %d: building the fields map: %v", id, diags)
		}
	}

	return workItemRecyclebinItemModel{
		ID:          workItemRecyclebinInt64(deleted.Id),
		Name:        witCatalogString(deleted.Name),
		Type:        witCatalogString(deleted.Type),
		Project:     witCatalogString(deleted.Project),
		DeletedBy:   witCatalogString(deleted.DeletedBy),
		DeletedDate: witCatalogString(deleted.DeletedDate),
		URL:         witCatalogString(deleted.Url),
		Fields:      fields,
	}, nil
}

func workItemRecyclebinInt64(i *int) types.Int64 {
	if i == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*i))
}

// workItemRecyclebinFieldText renders a field value as text: strings as they
// are, everything else (numbers, identities, booleans) as JSON.
func workItemRecyclebinFieldText(value interface{}) (string, error) {
	if s, ok := value.(string); ok {
		return s, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encoding value as JSON: %w", err)
	}
	return string(encoded), nil
}
