package extension

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ExtensionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ExtensionDataSource)(nil)
)

// ExtensionDataSource is the terraform-plugin-framework data source for betterado_extension.
type ExtensionDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionDataSource returns a new datasource.DataSource for betterado_extension.
func NewExtensionDataSource() datasource.DataSource {
	return &ExtensionDataSource{}
}

// extensionDataModel is the Terraform state model of the betterado_extension data source.
type extensionDataModel struct {
	ID          types.String `tfsdk:"id"`
	ExtensionID types.String `tfsdk:"extension_id"`
	PublisherID types.String `tfsdk:"publisher_id"`
	extensionRead
}

func (d *ExtensionDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_extension"
}

func (d *ExtensionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of this data source (publisher_id/extension_id).",
		},
		"extension_id": schema.StringAttribute{
			Required:    true,
			Description: "The extension identifier, for example `vss-code-search`.",
			Validators:  extensionIdentifierValidators(),
		},
		"publisher_id": schema.StringAttribute{
			Required:    true,
			Description: "The publisher identifier, for example `ms`.",
			Validators:  extensionIdentifierValidators(),
		},
		"disabled": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the extension is disabled.",
		},
		"version": schema.StringAttribute{
			Computed:    true,
			Description: "The installed version of the extension.",
		},
		"extension_name": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the extension.",
		},
		"publisher_name": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the publisher.",
		},
		"scope": schema.ListAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The list of OAuth scopes required by the extension.",
		},
	}
	for name, attribute := range extensionDataDetailAttributes() {
		attributes[name] = attribute
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to read an extension that is installed in the Azure DevOps organization, " +
			"including the built-in extensions, by its publisher and extension identifier.",
		Attributes: attributes,
	}
}

func (d *ExtensionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ExtensionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisherID := model.PublisherID.ValueString()
	extensionID := model.ExtensionID.ValueString()
	snapshot, err := loadExtensionSnapshot(ctx, d.client, publisherID, extensionID)
	if err != nil {
		summary := "Reading Azure DevOps Extension"
		if errors.Is(err, errExtensionNotFound) {
			summary = "Azure DevOps Extension not found"
		}
		resp.Diagnostics.AddError(summary, err.Error())
		return
	}

	read, diags := newExtensionRead(ctx, snapshot.extension, snapshot.lastVersionCheck)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.extensionRead = read
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", publisherID, extensionID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
