package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

const extensionRequestsAllID = "all"

var (
	_ datasource.DataSource                     = (*extensionRequestsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*extensionRequestsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*extensionRequestsDataSource)(nil)
)

// extensionRequestsDataSource is the implementation of the
// betterado_extension_requests data source.
type extensionRequestsDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionRequestsDataSource returns the betterado_extension_requests data source.
func NewExtensionRequestsDataSource() datasource.DataSource {
	return &extensionRequestsDataSource{}
}

var extensionRequestType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"request_state":             types.StringType,
	"request_date":              types.StringType,
	"requested_by_id":           types.StringType,
	"requested_by_display_name": types.StringType,
	"request_message":           types.StringType,
	"resolve_date":              types.StringType,
	"resolved_by_id":            types.StringType,
	"resolved_by_display_name":  types.StringType,
	"reject_message":            types.StringType,
}}

var extensionRequestedExtensionType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"publisher_name":         types.StringType,
	"extension_name":         types.StringType,
	"publisher_display_name": types.StringType,
	"request_count":          types.Int64Type,
	"requests":               types.ListType{ElemType: extensionRequestType},
}}

type extensionRequestsModel struct {
	ID                  types.String `tfsdk:"id"`
	PublisherName       types.String `tfsdk:"publisher_name"`
	ExtensionName       types.String `tfsdk:"extension_name"`
	RequestedExtensions types.List   `tfsdk:"requested_extensions"`
}

func (d *extensionRequestsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_requests"
}

func extensionRequestStringAttr(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *extensionRequestsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the requests users made to install extensions in the organisation (pending and resolved), optionally for one extension.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "`publisher_name/extension_name` when filtered, `all` otherwise."},
			"publisher_name": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the requests of this publisher's extension; set together with `extension_name`.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
			},
			"extension_name": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the requests of this extension; set together with `publisher_name`.",
				Validators:  []validator.String{extensionDataSegmentValidator{}},
			},
			"requested_extensions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The requested extensions, each with its requests. Empty when nobody requested anything.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"publisher_name":         extensionRequestStringAttr("The publisher of the requested extension."),
					"extension_name":         extensionRequestStringAttr("The name of the requested extension."),
					"publisher_display_name": extensionRequestStringAttr("The display name of the publisher."),
					"request_count":          schema.Int64Attribute{Computed: true, Description: "The total number of requests for the extension."},
					"requests": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Each request for the extension.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"request_state":             extensionRequestStringAttr("The state of the request: `open`, `accepted` or `rejected`."),
							"request_date":              extensionRequestStringAttr("When the request was made (RFC 3339)."),
							"requested_by_id":           extensionRequestStringAttr("The id of the user who made the request."),
							"requested_by_display_name": extensionRequestStringAttr("The display name of the user who made the request."),
							"request_message":           extensionRequestStringAttr("The justification the requester gave."),
							"resolve_date":              extensionRequestStringAttr("When the request was resolved (RFC 3339); empty while open."),
							"resolved_by_id":            extensionRequestStringAttr("The id of the user who resolved the request."),
							"resolved_by_display_name":  extensionRequestStringAttr("The display name of the user who resolved the request."),
							"reject_message":            extensionRequestStringAttr("The message supplied when the request was rejected."),
						}},
					},
				}},
			},
		},
	}
}

func (d *extensionRequestsDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.RequiredTogether(path.MatchRoot("publisher_name"), path.MatchRoot("extension_name")),
	}
}

func (d *extensionRequestsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func extensionRequestObject(r extensionmanagement.ExtensionRequest) (attr.Value, error) {
	var state string
	if r.RequestState != nil {
		state = string(*r.RequestState)
	}
	var byID, byName, resolvedID, resolvedName string
	if r.RequestedBy != nil {
		byID, byName = extensionIdentityParts(r.RequestedBy.Id, r.RequestedBy.DisplayName)
	}
	if r.ResolvedBy != nil {
		resolvedID, resolvedName = extensionIdentityParts(r.ResolvedBy.Id, r.ResolvedBy.DisplayName)
	}
	obj, diags := types.ObjectValue(extensionRequestType.AttrTypes, map[string]attr.Value{
		"request_state":             types.StringValue(state),
		"request_date":              types.StringValue(extensionTimeString(r.RequestDate)),
		"requested_by_id":           types.StringValue(byID),
		"requested_by_display_name": types.StringValue(byName),
		"request_message":           types.StringValue(extensionStringValue(r.RequestMessage)),
		"resolve_date":              types.StringValue(extensionTimeString(r.ResolveDate)),
		"resolved_by_id":            types.StringValue(resolvedID),
		"resolved_by_display_name":  types.StringValue(resolvedName),
		"reject_message":            types.StringValue(extensionStringValue(r.RejectMessage)),
	})
	if diags.HasError() {
		return nil, fmt.Errorf("building a request value: %v", diags)
	}
	return obj, nil
}

func extensionRequestedExtensionObject(e extensionmanagement.RequestedExtension) (attr.Value, error) {
	requests := []attr.Value{}
	if e.ExtensionRequests != nil {
		for _, r := range *e.ExtensionRequests {
			obj, err := extensionRequestObject(r)
			if err != nil {
				return nil, err
			}
			requests = append(requests, obj)
		}
	}
	requestList, diags := types.ListValue(extensionRequestType, requests)
	if diags.HasError() {
		return nil, fmt.Errorf("building the requests list: %v", diags)
	}
	var count int64
	if e.RequestCount != nil {
		count = int64(*e.RequestCount)
	}
	obj, diags := types.ObjectValue(extensionRequestedExtensionType.AttrTypes, map[string]attr.Value{
		"publisher_name":         types.StringValue(extensionStringValue(e.PublisherName)),
		"extension_name":         types.StringValue(extensionStringValue(e.ExtensionName)),
		"publisher_display_name": types.StringValue(extensionStringValue(e.PublisherDisplayName)),
		"request_count":          types.Int64Value(count),
		"requests":               requestList,
	})
	if diags.HasError() {
		return nil, fmt.Errorf("building a requested extension value: %v", diags)
	}
	return obj, nil
}

func (d *extensionRequestsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionRequestsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, ok := extensionDataSourceAPI(d.client, resp)
	if !ok {
		return
	}
	args := &extensionmgmtdata.RequestedExtensionsArgs{}
	id := extensionRequestsAllID
	if !model.PublisherName.IsNull() && !model.ExtensionName.IsNull() {
		publisher, extension := model.PublisherName.ValueString(), model.ExtensionName.ValueString()
		args.PublisherName, args.ExtensionName = &publisher, &extension
		id = publisher + extensionDataIDSeparator + extension
	}
	requested, err := api.GetRequestedExtensions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension requests", fmt.Sprintf("Listing extension requests (%s). Error: %v", id, err))
		return
	}
	elems := make([]attr.Value, 0, len(requested))
	for _, e := range requested {
		obj, err := extensionRequestedExtensionObject(e)
		if err != nil {
			resp.Diagnostics.AddError("Error reading extension requests", err.Error())
			return
		}
		elems = append(elems, obj)
	}
	list, diags := types.ListValue(extensionRequestedExtensionType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.RequestedExtensions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
