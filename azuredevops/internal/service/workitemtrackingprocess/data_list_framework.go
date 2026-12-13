package workitemtrackingprocess

// data_list_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_list data source (one picklist by id).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &listDataSource{}
	_ datasource.DataSourceWithConfigure = &listDataSource{}
)

type listDataSource struct {
	client *client.AggregatedClient
}

// NewListDataSource returns the picklist data source.
func NewListDataSource() datasource.DataSource {
	return &listDataSource{}
}

type listDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	IsSuggested types.Bool   `tfsdk:"is_suggested"`
	Items       types.List   `tfsdk:"items"`
	URL         types.String `tfsdk:"url"`
}

func (d *listDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_list"
}

func (d *listDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a picklist (a reusable set of allowed values for a work item field) from Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the picklist.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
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
			"items": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The items of the picklist, in the order the service returns them.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the picklist.",
			},
		},
	}
}

func (d *listDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *listDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_list data source Read: provider client not configured")
		return
	}

	var model listDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	listID, err := parseDataSourceUUID("id", model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid picklist id", err.Error())
		return
	}

	list, err := d.client.WorkItemTrackingProcessClient.GetList(ctx, workitemtrackingprocess.GetListArgs{ListId: &listID})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("picklist %s not found", listID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading picklist %s: %s", listID, err))
		return
	}
	if list == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading picklist %s: empty response", listID))
		return
	}

	items := []attr.Value{}
	if list.Items != nil {
		for _, item := range *list.Items {
			items = append(items, types.StringValue(item))
		}
	}
	itemList, diags := types.ListValue(types.StringType, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(listID.String())
	if list.Id != nil {
		model.ID = types.StringValue(list.Id.String())
	}
	model.Name = optionalString(list.Name)
	// Lower-cased like the list resource's type, so the two compare equal.
	model.Type = lowerOptionalString(list.Type)
	model.IsSuggested = optionalBool(list.IsSuggested)
	model.Items = itemList
	model.URL = optionalString(list.Url)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
