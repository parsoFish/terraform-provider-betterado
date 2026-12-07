package notification

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &notificationEventTypesDataSource{}
	_ datasource.DataSourceWithConfigure = &notificationEventTypesDataSource{}
)

// notificationEventTypesAllID is the data source id when no publisher filter is given.
const notificationEventTypesAllID = "all"

// notificationEventTypesDataSource implements the betterado_notification_event_types data source.
type notificationEventTypesDataSource struct {
	client *client.AggregatedClient
}

// NewNotificationEventTypesDataSource returns the framework data source for
// betterado_notification_event_types.
func NewNotificationEventTypesDataSource() datasource.DataSource {
	return &notificationEventTypesDataSource{}
}

// notificationEventTypesRoleModel is one role of an event type.
type notificationEventTypesRoleModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	SupportsGroups types.Bool   `tfsdk:"supports_groups"`
}

// notificationEventTypesItemModel is one event type of the list.
type notificationEventTypesItemModel struct {
	ID                         types.String                      `tfsdk:"id"`
	Name                       types.String                      `tfsdk:"name"`
	PublisherID                types.String                      `tfsdk:"publisher_id"`
	CategoryID                 types.String                      `tfsdk:"category_id"`
	CategoryName               types.String                      `tfsdk:"category_name"`
	Color                      types.String                      `tfsdk:"color"`
	Icon                       types.String                      `tfsdk:"icon"`
	CustomSubscriptionsAllowed types.Bool                        `tfsdk:"custom_subscriptions_allowed"`
	HasInitiator               types.Bool                        `tfsdk:"has_initiator"`
	SupportedScopes            []types.String                    `tfsdk:"supported_scopes"`
	Roles                      []notificationEventTypesRoleModel `tfsdk:"roles"`
}

// notificationEventTypesModel is the data source state model.
type notificationEventTypesModel struct {
	ID          types.String                      `tfsdk:"id"`
	PublisherID types.String                      `tfsdk:"publisher_id"`
	EventTypes  []notificationEventTypesItemModel `tfsdk:"event_types"`
}

func (d *notificationEventTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_event_types"
}

func notificationEventTypesComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func (d *notificationEventTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the notification event types the organisation offers, optionally those of one publisher.",
		Attributes: map[string]schema.Attribute{
			"id": notificationEventTypesComputedString("The publisher id the list is limited to, or `" + notificationEventTypesAllID + "`."),
			"publisher_id": schema.StringAttribute{
				Optional:    true,
				Description: "Limit the list to the event types of this publisher, e.g. `ms.vss-build.build-event-publisher`.",
				Validators:  []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
			},
			"event_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The event types.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":            notificationEventTypesComputedString("The unique identifier of the event type."),
					"name":          notificationEventTypesComputedString("The display name of the event type."),
					"publisher_id":  notificationEventTypesComputedString("The id of the publisher of the event type."),
					"category_id":   notificationEventTypesComputedString("The id of the category the event type is grouped under."),
					"category_name": notificationEventTypesComputedString("The name of the category the event type is grouped under."),
					"color":         notificationEventTypesComputedString("The colour representing the event type."),
					"icon":          notificationEventTypesComputedString("The icon representing the event type: a URL or a CSS class."),
					"custom_subscriptions_allowed": schema.BoolAttribute{
						Computed:    true,
						Description: "Whether custom subscriptions may be created for the event type.",
					},
					"has_initiator": schema.BoolAttribute{
						Computed:    true,
						Description: "Whether events of this type carry an initiator.",
					},
					"supported_scopes": schema.ListAttribute{
						Computed:    true,
						ElementType: types.StringType,
						Description: "The scopes the event type supports.",
					},
					"roles": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The roles of the event, used by role based subscriptions.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"id":   notificationEventTypesComputedString("The role id used by the event."),
							"name": notificationEventTypesComputedString("The role name shown in the UI."),
							"supports_groups": schema.BoolAttribute{
								Computed:    true,
								Description: "Whether the role may be a group rather than only an individual user.",
							},
						}},
					},
				}},
			},
		},
	}
}

func (d *notificationEventTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *notificationEventTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config notificationEventTypesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "NotificationClient is nil; cannot read.")
		return
	}

	args := notificationapi.ListEventTypesArgs{}
	if !config.PublisherID.IsNull() && !config.PublisherID.IsUnknown() {
		publisherID := config.PublisherID.ValueString()
		args.PublisherId = &publisherID
	}
	eventTypes, err := d.client.NotificationClient.ListEventTypes(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing notification event types", err.Error())
		return
	}

	state := notificationEventTypesFlatten(config, eventTypes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// notificationEventTypesFlatten maps the listed event types to the state model.
// The list is never null: a publisher without event types yields an empty list.
func notificationEventTypesFlatten(config notificationEventTypesModel, eventTypes *[]notificationapi.NotificationEventType) notificationEventTypesModel {
	state := notificationEventTypesModel{
		ID:          types.StringValue(notificationEventTypesAllID),
		PublisherID: config.PublisherID,
		EventTypes:  []notificationEventTypesItemModel{},
	}
	if !config.PublisherID.IsNull() && !config.PublisherID.IsUnknown() {
		state.ID = config.PublisherID
	}
	if eventTypes == nil {
		return state
	}
	for _, et := range *eventTypes {
		state.EventTypes = append(state.EventTypes, notificationEventTypesFlattenItem(et))
	}
	return state
}

func notificationEventTypesFlattenItem(et notificationapi.NotificationEventType) notificationEventTypesItemModel {
	item := notificationEventTypesItemModel{
		ID:                         types.StringPointerValue(et.Id),
		Name:                       types.StringPointerValue(et.Name),
		PublisherID:                types.StringNull(),
		CategoryID:                 types.StringNull(),
		CategoryName:               types.StringNull(),
		Color:                      types.StringPointerValue(et.Color),
		Icon:                       types.StringPointerValue(et.Icon),
		CustomSubscriptionsAllowed: types.BoolPointerValue(et.CustomSubscriptionsAllowed),
		HasInitiator:               types.BoolPointerValue(et.HasInitiator),
		SupportedScopes:            []types.String{},
		Roles:                      []notificationEventTypesRoleModel{},
	}
	if et.EventPublisher != nil {
		item.PublisherID = types.StringPointerValue(et.EventPublisher.Id)
	}
	if et.Category != nil {
		item.CategoryID = types.StringPointerValue(et.Category.Id)
		item.CategoryName = types.StringPointerValue(et.Category.Name)
	}
	if et.SupportedScopes != nil {
		for _, scope := range *et.SupportedScopes {
			item.SupportedScopes = append(item.SupportedScopes, types.StringValue(scope))
		}
	}
	if et.Roles != nil {
		for _, role := range *et.Roles {
			item.Roles = append(item.Roles, notificationEventTypesRoleModel{
				ID:             types.StringPointerValue(role.Id),
				Name:           types.StringPointerValue(role.Name),
				SupportsGroups: types.BoolPointerValue(role.SupportsGroups),
			})
		}
	}
	return item
}
