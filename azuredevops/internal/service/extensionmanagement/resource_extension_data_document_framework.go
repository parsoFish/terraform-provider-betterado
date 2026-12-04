package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ExtensionDataDocumentResource)(nil)
	_ resource.ResourceWithConfigure   = (*ExtensionDataDocumentResource)(nil)
	_ resource.ResourceWithImportState = (*ExtensionDataDocumentResource)(nil)
)

// ExtensionDataDocumentResource is the terraform-plugin-framework implementation
// of betterado_extension_data_document: one document in the data store of an
// installed extension.
type ExtensionDataDocumentResource struct {
	client *client.AggregatedClient
}

// NewExtensionDataDocumentResource returns a new resource.Resource for betterado_extension_data_document.
func NewExtensionDataDocumentResource() resource.Resource {
	return &ExtensionDataDocumentResource{}
}

type extensionDataDocumentModel struct {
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

func (m extensionDataDocumentModel) key() extensionDataKey {
	return extensionDataKey{
		PublisherName:  m.PublisherName.ValueString(),
		ExtensionName:  m.ExtensionName.ValueString(),
		ScopeType:      m.ScopeType.ValueString(),
		ScopeValue:     m.ScopeValue.ValueString(),
		CollectionName: m.CollectionName.ValueString(),
		DocumentID:     m.DocumentID.ValueString(),
	}
}

func (r *ExtensionDataDocumentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_data_document"
}

func extensionDataRequiredForceNewString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:      true,
		Description:   description,
		Validators:    []validator.String{extensionDataSegmentValidator{}},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

func (r *ExtensionDataDocumentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one document in the data store of an installed Azure DevOps extension.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the document: `publisher_name/extension_name/scope_type/scope_value/collection_name/document_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"publisher_name": extensionDataRequiredForceNewString("The publisher of the installed extension that owns the data store."),
			"extension_name": extensionDataRequiredForceNewString("The name of the installed extension that owns the data store."),
			"scope_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(extensionDataDefaultScopeType),
				Description: "The scope type of the collection: `Default` (shared) or `User` (per user). Defaults to `Default`.",
				Validators:  []validator.String{stringvalidator.OneOf("Default", "User")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"scope_value": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(extensionDataDefaultScopeValue),
				Description: "The scope value of the collection: `Current` for the `Default` scope type, `Me` for `User`. Defaults to `Current`.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"collection_name": extensionDataRequiredForceNewString("The name of the collection that holds the document. The service creates the collection with its first document."),
			"document_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the document. When omitted the service assigns one. Changing it replaces the document.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"content": schema.StringAttribute{
				Required:    true,
				Description: "The document's own properties as a JSON object, for example `jsonencode({ note = \"hello\" })`. The reserved members `id` and `__etag` are managed by the service and must not be set.",
				Validators:  []validator.String{extensionDataContentValidator{}},
			},
			"etag": schema.Int64Attribute{
				Computed:    true,
				Description: "The document's `__etag`, the version counter the service raises on every write.",
			},
		},
	}
}

func (r *ExtensionDataDocumentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// write sends the document with the given method and returns the state built
// from the write's own response (the service is eventually consistent, so a
// read straight after the write is never trusted).
func (r *ExtensionDataDocumentResource) write(ctx context.Context, plan extensionDataDocumentModel, create bool) (extensionDataDocumentModel, error) {
	api, err := extensionDataClient(r.client)
	if err != nil {
		return plan, err
	}
	key := plan.key()
	body, err := buildExtensionDataBody(plan.Content.ValueString(), key.DocumentID)
	if err != nil {
		return plan, err
	}
	args := &extensionmgmtdata.WriteDocumentArgs{CollectionArgs: key.collectionArgs(), Document: body}
	var raw extensionmgmtdata.Document
	if create {
		raw, err = api.CreateDocument(ctx, args)
	} else {
		raw, err = api.SetDocument(ctx, args)
	}
	if err != nil {
		return plan, err
	}
	written, err := splitExtensionDataDocument(raw)
	if err != nil {
		return plan, err
	}
	key.DocumentID = written.ID
	plan.DocumentID = types.StringValue(written.ID)
	plan.ID = types.StringValue(key.ID())
	plan.Etag = types.Int64Value(written.Etag)
	return plan, nil
}

func (r *ExtensionDataDocumentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan extensionDataDocumentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.DocumentID.IsUnknown() {
		plan.DocumentID = types.StringNull()
	}
	state, err := r.write(ctx, plan, true)
	if err != nil {
		resp.Diagnostics.AddError("Error creating extension data document",
			fmt.Sprintf("Creating a document in collection %s of extension %s/%s. Error: %v",
				plan.CollectionName.ValueString(), plan.PublisherName.ValueString(), plan.ExtensionName.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ExtensionDataDocumentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state extensionDataDocumentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, err := extensionDataClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	key := state.key()
	raw, err := api.GetDocument(ctx, key.documentArgs())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading extension data document", fmt.Sprintf("Reading %s. Error: %v", key.ID(), err))
		return
	}
	doc, err := splitExtensionDataDocument(raw)
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension data document", fmt.Sprintf("Reading %s. Error: %v", key.ID(), err))
		return
	}
	state.ID = types.StringValue(key.ID())
	state.DocumentID = types.StringValue(doc.ID)
	state.Etag = types.Int64Value(doc.Etag)
	// Keep the configured spelling while the data is the same; show the
	// service's data when it drifted.
	if state.Content.IsNull() || !extensionDataContentEqual(state.Content.ValueString(), doc.Content) {
		state.Content = types.StringValue(doc.Content)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ExtensionDataDocumentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior extensionDataDocumentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The document id never changes in place (it forces replacement).
	plan.DocumentID = prior.DocumentID
	state, err := r.write(ctx, plan, false)
	if err != nil {
		resp.Diagnostics.AddError("Error updating extension data document", fmt.Sprintf("Updating %s. Error: %v", prior.ID.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ExtensionDataDocumentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state extensionDataDocumentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, err := extensionDataClient(r.client)
	if err != nil {
		resp.Diagnostics.AddError("Provider not configured", err.Error())
		return
	}
	key := state.key()
	if err := api.DeleteDocument(ctx, key.documentArgs()); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting extension data document", fmt.Sprintf("Deleting %s. Error: %v", key.ID(), err))
	}
}

func (r *ExtensionDataDocumentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	key, err := parseExtensionDataDocumentID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	for attr, value := range map[string]string{
		"id":              key.ID(),
		"publisher_name":  key.PublisherName,
		"extension_name":  key.ExtensionName,
		"scope_type":      key.ScopeType,
		"scope_value":     key.ScopeValue,
		"collection_name": key.CollectionName,
		"document_id":     key.DocumentID,
	} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attr), value)...)
	}
}
