package servicehook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const eventTypeDataSourceName = "betterado_servicehook_event_type"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookEventTypeDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookEventTypeDataSource)(nil)
)

// NewServicehookEventTypeDataSource returns the framework data source for
// betterado_servicehook_event_type.
func NewServicehookEventTypeDataSource() datasource.DataSource {
	return &servicehookEventTypeDataSource{}
}

// servicehookEventTypeDataSource reads one event type of a publisher.
type servicehookEventTypeDataSource struct {
	client *client.AggregatedClient
}

// eventTypeDataModel is the tfsdk model of betterado_servicehook_event_type.
type eventTypeDataModel struct {
	ID                        types.String                     `tfsdk:"id"`
	PublisherID               types.String                     `tfsdk:"publisher_id"`
	EventTypeID               types.String                     `tfsdk:"event_type_id"`
	Name                      types.String                     `tfsdk:"name"`
	Description               types.String                     `tfsdk:"description"`
	SupportedResourceVersions types.List                       `tfsdk:"supported_resource_versions"`
	InputDescriptors          []publishersInputDescriptorModel `tfsdk:"input_descriptors"`
}

func (d *servicehookEventTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_event_type"
}

func (d *servicehookEventTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := eventTypeFields()
	attrs["id"] = schema.StringAttribute{Computed: true, Description: "`<publisher_id>/<event_type_id>`."}
	attrs["publisher_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The publisher of the event type, for example `tfs`. `rm`, `azurecontainerregistry` and `dockerhub` are served by the release host; the data source asks the right one.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["event_type_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The identifier of the event type, for example `git.push`.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one event type of a service hooks publisher, with its input descriptors and the versions of its resource payload.",
		Attributes:  attrs,
	}
}

func (d *servicehookEventTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *servicehookEventTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model eventTypeDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	publisherID, eventTypeID := model.PublisherID.ValueString(), model.EventTypeID.ValueString()

	hooks, err := eventTypeHooksClient(d.client, publisherID, eventTypeDataSourceName)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	found, err := hooks.GetEventType(d.client.Ctx, servicehooks.GetEventTypeArgs{PublisherId: &publisherID, EventTypeId: &eventTypeID})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading event type %q of publisher %q: %s", eventTypeID, publisherID, err))
		return
	}
	if found == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("the service returned no event type %q for publisher %q", eventTypeID, publisherID))
		return
	}

	flat, diags := flattenEventType(ctx, *found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(publisherID + "/" + eventTypeID)
	model.Name = flat.Name
	model.Description = flat.Description
	model.SupportedResourceVersions = flat.SupportedResourceVersions
	model.InputDescriptors = flat.InputDescriptors
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
