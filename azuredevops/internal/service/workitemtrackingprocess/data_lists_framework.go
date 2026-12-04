package workitemtrackingprocess

// data_lists_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_lists data source (picklist metadata).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &listsDataSource{}
	_ datasource.DataSourceWithConfigure = &listsDataSource{}
)

type listsDataSource struct {
	client *client.AggregatedClient
}

// NewListsDataSource returns the picklists data source.
func NewListsDataSource() datasource.DataSource {
	return &listsDataSource{}
}

type listsDataSourceModel struct {
	ID    types.String `tfsdk:"id"`
	Lists types.List   `tfsdk:"lists"`
}

// listsDataSourceID is the fixed id of the data source: the picklists are
// organisation-wide, so there is nothing to key the read on.
const listsDataSourceID = "workitemtrackingprocess_lists"

var listMetadataAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"type":         types.StringType,
	"is_suggested": types.BoolType,
	"url":          types.StringType,
}

func (d *listsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_lists"
}

func (d *listsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the picklists of the organisation (metadata only; read one picklist for its items).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source.",
			},
			"lists": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The picklists.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the picklist.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the picklist.",
						},
						"type": schema.StringAttribute{
							Computed:    true,
							Description: "Data type of the picklist items, `string` or `integer`.",
						},
						"is_suggested": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether values outside the list are allowed.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "URL of the picklist.",
						},
					},
				},
			},
		},
	}
}

func (d *listsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *listsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_lists data source Read: provider client not configured")
		return
	}

	metadata, err := d.client.WorkItemTrackingProcessClient.GetListsMetadata(ctx, workitemtrackingprocess.GetListsMetadataArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading picklists: %s", err))
		return
	}

	objs := []attr.Value{}
	if metadata != nil {
		for _, m := range *metadata {
			id := types.StringNull()
			if m.Id != nil {
				id = types.StringValue(m.Id.String())
			}
			obj, diags := types.ObjectValue(listMetadataAttrTypes, map[string]attr.Value{
				"id":           id,
				"name":         optionalString(m.Name),
				"type":         lowerOptionalString(m.Type),
				"is_suggested": optionalBool(m.IsSuggested),
				"url":          optionalString(m.Url),
			})
			resp.Diagnostics.Append(diags...)
			objs = append(objs, obj)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	lists, diags := types.ListValue(types.ObjectType{AttrTypes: listMetadataAttrTypes}, objs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model := listsDataSourceModel{ID: types.StringValue(listsDataSourceID), Lists: lists}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
