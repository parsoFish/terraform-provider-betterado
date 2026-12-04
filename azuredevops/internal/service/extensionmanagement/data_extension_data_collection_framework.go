package extensionmanagement

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*extensionDataCollectionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*extensionDataCollectionDataSource)(nil)
)

// extensionDataCollectionDataSource is the implementation of the
// betterado_extension_data_collection data source.
type extensionDataCollectionDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionDataCollectionDataSource returns the betterado_extension_data_collection data source.
func NewExtensionDataCollectionDataSource() datasource.DataSource {
	return &extensionDataCollectionDataSource{}
}

var extensionDataCollectionDocumentType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"document_id": types.StringType,
	"etag":        types.Int64Type,
	"content":     types.StringType,
}}

type extensionDataCollectionModel struct {
	ID             types.String `tfsdk:"id"`
	PublisherName  types.String `tfsdk:"publisher_name"`
	ExtensionName  types.String `tfsdk:"extension_name"`
	ScopeType      types.String `tfsdk:"scope_type"`
	ScopeValue     types.String `tfsdk:"scope_value"`
	CollectionName types.String `tfsdk:"collection_name"`
	Documents      types.List   `tfsdk:"documents"`
}

func (d *extensionDataCollectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_data_collection"
}

func (d *extensionDataCollectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists every document of a data-store collection of an installed Azure DevOps extension.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, Description: "The id of the collection: `publisher_name/extension_name/scope_type/scope_value/collection_name`."},
			"publisher_name": extensionDataRequiredSegment("The publisher of the installed extension that owns the data store."),
			"extension_name": extensionDataRequiredSegment("The name of the installed extension that owns the data store."),
			"scope_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The scope type of the collection: `Default` or `User`. Defaults to `Default`.",
				Validators:  []validator.String{stringvalidator.OneOf("Default", "User")},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The scope value of the collection. Defaults to `Current`.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
			},
			"collection_name": extensionDataRequiredSegment("The name of the collection."),
			"documents": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The documents of the collection, ordered by document id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"document_id": schema.StringAttribute{Computed: true, Description: "The id of the document."},
					"etag":        schema.Int64Attribute{Computed: true, Description: "The document's `__etag`."},
					"content":     schema.StringAttribute{Computed: true, Description: "The document's own properties as compact JSON (without `id` and `__etag`)."},
				}},
			},
		},
	}
}

func (d *extensionDataCollectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *extensionDataCollectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionDataCollectionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, ok := extensionDataSourceAPI(d.client, resp)
	if !ok {
		return
	}
	key := extensionDataKey{
		PublisherName:  model.PublisherName.ValueString(),
		ExtensionName:  model.ExtensionName.ValueString(),
		ScopeType:      extensionStringOrDefault(model.ScopeType, extensionDataDefaultScopeType),
		ScopeValue:     extensionStringOrDefault(model.ScopeValue, extensionDataDefaultScopeValue),
		CollectionName: model.CollectionName.ValueString(),
	}
	collection := key.collectionArgs()
	raws, err := api.ListDocuments(ctx, &collection)
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension data collection", fmt.Sprintf("Listing documents of %s. Error: %v", key.CollectionID(), err))
		return
	}
	docs := make([]extensionDataDocument, 0, len(raws))
	for _, raw := range raws {
		doc, err := splitExtensionDataDocument(raw)
		if err != nil {
			resp.Diagnostics.AddError("Error reading extension data collection", fmt.Sprintf("Listing documents of %s. Error: %v", key.CollectionID(), err))
			return
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })

	elems := make([]attr.Value, 0, len(docs))
	for _, doc := range docs {
		obj, diags := types.ObjectValue(extensionDataCollectionDocumentType.AttrTypes, map[string]attr.Value{
			"document_id": types.StringValue(doc.ID),
			"etag":        types.Int64Value(doc.Etag),
			"content":     types.StringValue(doc.Content),
		})
		resp.Diagnostics.Append(diags...)
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(extensionDataCollectionDocumentType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(key.CollectionID())
	model.ScopeType = types.StringValue(key.ScopeType)
	model.ScopeValue = types.StringValue(key.ScopeValue)
	model.Documents = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
