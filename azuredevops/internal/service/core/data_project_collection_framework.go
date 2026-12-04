package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectCollectionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectCollectionDataSource)(nil)
)

// ProjectCollectionDataSource is the terraform-plugin-framework implementation
// of data.betterado_project_collection.
type ProjectCollectionDataSource struct {
	client *client.AggregatedClient
}

// NewProjectCollectionDataSource returns a new datasource.DataSource.
func NewProjectCollectionDataSource() datasource.DataSource {
	return &ProjectCollectionDataSource{}
}

type projectCollectionDataModel struct {
	ID                       types.String `tfsdk:"id"`
	CollectionID             types.String `tfsdk:"collection_id"`
	Name                     types.String `tfsdk:"name"`
	Description              types.String `tfsdk:"description"`
	State                    types.String `tfsdk:"state"`
	ProcessCustomizationType types.String `tfsdk:"process_customization_type"`
	AvatarURL                types.String `tfsdk:"avatar_url"`
}

func (d *ProjectCollectionDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_collection"
}

func (d *ProjectCollectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a project collection. On Azure DevOps Services the organization itself is the only collection.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The collection id.",
			},
			"collection_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The collection id. Exactly one of `collection_id` and `name` is set.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The collection name. Exactly one of `collection_id` and `name` is set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("collection_id")),
				},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The collection description.",
			},
			"state": schema.StringAttribute{
				Computed:    true,
				Description: "The collection state.",
			},
			"process_customization_type": schema.StringAttribute{
				Computed:    true,
				Description: "How the collection's processes are customised: `xml` or `inherited`.",
			},
			"avatar_url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the collection avatar.",
			},
		},
	}
}

func (d *ProjectCollectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *ProjectCollectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectCollectionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key := model.CollectionID.ValueString()
	if key == "" {
		key = model.Name.ValueString()
	}
	collection, err := d.client.CoreClient.GetProjectCollection(d.client.Ctx, core.GetProjectCollectionArgs{
		CollectionId: converter.String(key),
	})
	if err != nil {
		resp.Diagnostics.AddError("reading project collection", fmt.Sprintf("Error reading project collection %q: %v", key, err))
		return
	}
	if collection == nil || collection.Id == nil {
		resp.Diagnostics.AddError("reading project collection", fmt.Sprintf("The service returned no collection for %q.", key))
		return
	}

	model.ID = types.StringValue(collection.Id.String())
	model.CollectionID = types.StringValue(collection.Id.String())
	model.Name = types.StringPointerValue(collection.Name)
	model.Description = types.StringPointerValue(collection.Description)
	model.State = types.StringPointerValue(collection.State)
	model.AvatarURL = types.StringPointerValue(collection.AvatarUrl)
	model.ProcessCustomizationType = types.StringNull()
	if collection.ProcessCustomizationType != nil {
		model.ProcessCustomizationType = types.StringValue(string(*collection.ProcessCustomizationType))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
