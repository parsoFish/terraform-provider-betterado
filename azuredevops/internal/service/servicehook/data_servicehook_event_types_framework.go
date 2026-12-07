package servicehook

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const eventTypesDataSourceName = "betterado_servicehook_event_types"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookEventTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookEventTypesDataSource)(nil)
)

// NewServicehookEventTypesDataSource returns the framework data source for
// betterado_servicehook_event_types.
func NewServicehookEventTypesDataSource() datasource.DataSource {
	return &servicehookEventTypesDataSource{}
}

// servicehookEventTypesDataSource lists the event types of one publisher.
type servicehookEventTypesDataSource struct {
	client *client.AggregatedClient
}

// eventTypesDataModel is the tfsdk model of betterado_servicehook_event_types.
type eventTypesDataModel struct {
	ID          types.String               `tfsdk:"id"`
	PublisherID types.String               `tfsdk:"publisher_id"`
	EventTypes  []publishersEventTypeModel `tfsdk:"event_types"`
}

func (d *servicehookEventTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_event_types"
}

func (d *servicehookEventTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	eventAttrs := eventTypeFields()
	eventAttrs["id"] = schema.StringAttribute{Computed: true, Description: "The identifier of the event type, for example `git.push`."}
	resp.Schema = schema.Schema{
		Description: "Lists the event types of one service hooks publisher, with their input descriptors and the versions of their resource payloads.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The publisher ID."},
			"publisher_id": schema.StringAttribute{
				Required:    true,
				Description: "The publisher whose event types are listed, for example `tfs`. `rm`, `azurecontainerregistry` and `dockerhub` are served by the release host; the data source asks the right one.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"event_types": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The event types of the publisher, ordered by id.",
				NestedObject: schema.NestedAttributeObject{Attributes: eventAttrs},
			},
		},
	}
}

func (d *servicehookEventTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicehookEventTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model eventTypesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	publisherID := model.PublisherID.ValueString()

	hooks, err := eventTypeHooksClient(d.client, publisherID, eventTypesDataSourceName)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	listed, err := hooks.ListEventTypes(d.client.Ctx, servicehooks.ListEventTypesArgs{PublisherId: &publisherID})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing the event types of publisher %q: %s", publisherID, err))
		return
	}

	found := []servicehooks.EventTypeDescriptor{}
	if listed != nil {
		found = append(found, *listed...)
	}
	sort.SliceStable(found, func(i, j int) bool { return consumerActionDeref(found[i].Id) < consumerActionDeref(found[j].Id) })

	model.EventTypes = make([]publishersEventTypeModel, 0, len(found))
	for _, e := range found {
		flat, diags := flattenEventType(ctx, e)
		resp.Diagnostics.Append(diags...)
		model.EventTypes = append(model.EventTypes, flat)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(publisherID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
