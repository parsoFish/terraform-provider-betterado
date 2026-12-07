package collection

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

var (
	_ datasource.DataSource              = &collectionAvatarDataSource{}
	_ datasource.DataSourceWithConfigure = &collectionAvatarDataSource{}
)

// collectionAvatarDataSource implements the betterado_collection_avatar data source.
type collectionAvatarDataSource struct {
	avatars orgcollection.Client
}

// NewCollectionAvatarDataSource returns a new framework data source for betterado_collection_avatar.
func NewCollectionAvatarDataSource() datasource.DataSource {
	return &collectionAvatarDataSource{}
}

func (d *collectionAvatarDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_collection_avatar"
}

func (d *collectionAvatarDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the avatar image of an Azure DevOps organization (collection).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The collection id (the same as `collection_id`).",
			},
			"collection_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the collection. Defaults to the collection the provider's credentials belong to.",
			},
			"value": schema.StringAttribute{
				Computed:    true,
				Description: "The avatar image, base64-encoded.",
			},
			"content_type": schema.StringAttribute{
				Computed:    true,
				Description: "The media type the service serves the avatar as.",
			},
			"size_bytes": schema.Int64Attribute{
				Computed:    true,
				Description: "The size in bytes of the avatar image.",
			},
			"sha256": schema.StringAttribute{
				Computed:    true,
				Description: "The hex SHA-256 of the avatar image.",
			},
		},
	}
}

func (d *collectionAvatarDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c, ok := collectionConfigure(req.ProviderData, &resp.Diagnostics); ok {
		d.avatars = c
	}
}

// collectionAvatarDataModel is the state of the data source.
type collectionAvatarDataModel struct {
	ID           types.String `tfsdk:"id"`
	CollectionID types.String `tfsdk:"collection_id"`
	Value        types.String `tfsdk:"value"`
	ContentType  types.String `tfsdk:"content_type"`
	SizeBytes    types.Int64  `tfsdk:"size_bytes"`
	SHA256       types.String `tfsdk:"sha256"`
}

func (d *collectionAvatarDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !collectionReady(d.avatars, "betterado_collection_avatar", &resp.Diagnostics) {
		return
	}
	var model collectionAvatarDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	collectionID, err := collectionOwnID(ctx, d.avatars, model.CollectionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Resolving the collection failed", err.Error())
		return
	}
	img, err := d.avatars.GetAvatar(ctx, collectionID)
	if err != nil {
		resp.Diagnostics.AddError("Reading the collection avatar failed", fmt.Sprintf("collection %q: %s", collectionID, err))
		return
	}
	model.ID = types.StringValue(collectionID)
	model.CollectionID = types.StringValue(collectionID)
	model.Value = types.StringValue(base64.StdEncoding.EncodeToString(img.Data))
	model.ContentType = types.StringValue(img.ContentType)
	model.SizeBytes = types.Int64Value(int64(len(img.Data)))
	model.SHA256 = types.StringValue(collectionImageDigest(img.Data))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
