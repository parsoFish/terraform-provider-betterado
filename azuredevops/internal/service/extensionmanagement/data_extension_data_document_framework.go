package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*extensionDataDocumentDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*extensionDataDocumentDataSource)(nil)
)

// extensionDataDocumentDataSource is the implementation of the
// betterado_extension_data_document data source.
type extensionDataDocumentDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionDataDocumentDataSource returns the betterado_extension_data_document data source.
func NewExtensionDataDocumentDataSource() datasource.DataSource {
	return &extensionDataDocumentDataSource{}
}

func (d *extensionDataDocumentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_data_document"
}

func extensionDataRequiredSegment(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: description,
		Validators:  []validator.String{extensionDataSegmentValidator{}},
	}
}

func (d *extensionDataDocumentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one document from the data store of an installed Azure DevOps extension.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, Description: "The id of the document: `publisher_name/extension_name/scope_type/scope_value/collection_name/document_id`."},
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
			"collection_name": extensionDataRequiredSegment("The name of the collection that holds the document."),
			"document_id":     extensionDataRequiredSegment("The id of the document."),
			"content":         schema.StringAttribute{Computed: true, Description: "The document's own properties as compact JSON (without `id` and `__etag`); read it with `jsondecode`."},
			"etag":            schema.Int64Attribute{Computed: true, Description: "The document's `__etag`."},
		},
	}
}

func (d *extensionDataDocumentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

type extensionDataDocumentDataModel struct {
	ID             types.String `tfsdk:"id"`
	PublisherName  types.String `tfsdk:"publisher_name"`
	ExtensionName  types.String `tfsdk:"extension_name"`
	ScopeType      types.String `tfsdk:"scope_type"`
	ScopeValue     types.String `tfsdk:"scope_value"`
	CollectionName types.String `tfsdk:"collection_name"`
	DocumentID     types.String `tfsdk:"document_id"`
	Content        types.String `tfsdk:"content"`
	Etag           types.Int64  `tfsdk:"etag"`
}

// extensionStringOrDefault returns the configured scope or its default.
func extensionStringOrDefault(v types.String, fallback string) string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return fallback
	}
	return v.ValueString()
}

func (d *extensionDataDocumentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionDataDocumentDataModel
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
		DocumentID:     model.DocumentID.ValueString(),
	}
	raw, err := api.GetDocument(ctx, key.documentArgs())
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension data document", fmt.Sprintf("Reading %s. Error: %v", key.ID(), err))
		return
	}
	doc, err := splitExtensionDataDocument(raw)
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension data document", fmt.Sprintf("Reading %s. Error: %v", key.ID(), err))
		return
	}
	model.ID = types.StringValue(key.ID())
	model.ScopeType = types.StringValue(key.ScopeType)
	model.ScopeValue = types.StringValue(key.ScopeValue)
	model.Content = types.StringValue(doc.Content)
	model.Etag = types.Int64Value(doc.Etag)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
