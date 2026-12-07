package serviceendpoint

import (
	"context"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ServiceEndpointOAuthConfigurationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceEndpointOAuthConfigurationsDataSource)(nil)
)

// NewServiceEndpointOAuthConfigurationsDataSource is the constructor for the framework provider.
func NewServiceEndpointOAuthConfigurationsDataSource() datasource.DataSource {
	return &ServiceEndpointOAuthConfigurationsDataSource{}
}

// ServiceEndpointOAuthConfigurationsDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_oauth_configurations data
// source: the OAuth configurations service connections can authenticate with.
type ServiceEndpointOAuthConfigurationsDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointOAuthConfigurationsDataModel struct {
	EndpointType   types.String                              `tfsdk:"endpoint_type"`
	ActionFilter   types.String                              `tfsdk:"action_filter"`
	Configurations []serviceEndpointOAuthConfigurationsEntry `tfsdk:"configurations"`
}

type serviceEndpointOAuthConfigurationsEntry struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	EndpointType types.String `tfsdk:"endpoint_type"`
	URL          types.String `tfsdk:"url"`
	ClientID     types.String `tfsdk:"client_id"`
	CreatedOn    types.String `tfsdk:"created_on"`
	ModifiedOn   types.String `tfsdk:"modified_on"`
}

// Action filters the service accepts.
var serviceEndpointOAuthConfigurationsActions = []string{"none", "manage", "use"}

func (d *ServiceEndpointOAuthConfigurationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_oauth_configurations"
}

func (d *ServiceEndpointOAuthConfigurationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the OAuth configurations of the organisation. The client secret is never returned by the API and is not exposed.",
		Attributes: map[string]schema.Attribute{
			"endpoint_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the configurations of this service connection type.",
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the configurations the caller may `manage` or `use`; one of `none`, `manage`, `use`.",
				Validators:  []validator.String{stringvalidator.OneOf(serviceEndpointOAuthConfigurationsActions...)},
			},
			"configurations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The OAuth configurations, ordered by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":            schema.StringAttribute{Computed: true, Description: "The ID of the configuration."},
						"name":          schema.StringAttribute{Computed: true, Description: "The name of the configuration."},
						"endpoint_type": schema.StringAttribute{Computed: true, Description: "The service connection type the configuration is for."},
						"url":           schema.StringAttribute{Computed: true, Description: "The URL of the OAuth provider."},
						"client_id":     schema.StringAttribute{Computed: true, Description: "The client ID of the registered OAuth application."},
						"created_on":    schema.StringAttribute{Computed: true, Description: "When the configuration was created, as an RFC 3339 timestamp."},
						"modified_on":   schema.StringAttribute{Computed: true, Description: "When the configuration was last modified, as an RFC 3339 timestamp."},
					},
				},
			},
		},
	}
}

func (d *ServiceEndpointOAuthConfigurationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointOAuthConfigurationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OAuthConfigurationListClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointOAuthConfigurationsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := d.client.OAuthConfigurationListClient.ListOAuthConfigurations(ctx,
		config.EndpointType.ValueString(), config.ActionFilter.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading OAuth configurations", err.Error())
		return
	}

	config.Configurations = seOAuthConfigurationsFlatten(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// seOAuthConfigurationsFlatten converts the configurations to state, ordered
// by name and then ID so the result is stable between reads.
func seOAuthConfigurationsFlatten(found []serviceendpoint.OAuthConfiguration) []serviceEndpointOAuthConfigurationsEntry {
	entries := make([]serviceEndpointOAuthConfigurationsEntry, 0, len(found))
	for _, c := range found {
		entry := serviceEndpointOAuthConfigurationsEntry{
			ID:           types.StringValue(""),
			Name:         seTypesString(c.Name),
			EndpointType: seTypesString(c.EndpointType),
			URL:          seTypesString(c.Url),
			ClientID:     seTypesString(c.ClientId),
			CreatedOn:    types.StringValue(""),
			ModifiedOn:   types.StringValue(""),
		}
		if c.Id != nil {
			entry.ID = types.StringValue(c.Id.String())
		}
		if c.CreatedOn != nil {
			entry.CreatedOn = types.StringValue(c.CreatedOn.Time.UTC().Format(time.RFC3339))
		}
		if c.ModifiedOn != nil {
			entry.ModifiedOn = types.StringValue(c.ModifiedOn.Time.UTC().Format(time.RFC3339))
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Name.ValueString() != entries[j].Name.ValueString() {
			return entries[i].Name.ValueString() < entries[j].Name.ValueString()
		}
		return entries[i].ID.ValueString() < entries[j].ID.ValueString()
	})
	return entries
}
