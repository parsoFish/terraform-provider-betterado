package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfiguration"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointOAuthConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointOAuthConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointOAuthConfigurationDataSource)(nil)
)

// NewServiceEndpointOAuthConfigurationDataSource is the constructor for the framework provider.
func NewServiceEndpointOAuthConfigurationDataSource() datasource.DataSource {
	return &ServiceEndpointOAuthConfigurationDataSource{}
}

// ServiceEndpointOAuthConfigurationDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_oauth_configuration data source.
type ServiceEndpointOAuthConfigurationDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointOAuthConfigurationDataModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	EndpointType types.String `tfsdk:"endpoint_type"`
	URL          types.String `tfsdk:"url"`
	ClientID     types.String `tfsdk:"client_id"`
	CreatedBy    types.String `tfsdk:"created_by"`
	CreatedOn    types.String `tfsdk:"created_on"`
	ModifiedBy   types.String `tfsdk:"modified_by"`
	ModifiedOn   types.String `tfsdk:"modified_on"`
}

func (d *ServiceEndpointOAuthConfigurationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_oauth_configuration"
}

func (d *ServiceEndpointOAuthConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing organisation-level OAuth configuration for service connections. The client secret is never returned by the service and is not exposed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The ID of the OAuth configuration. Exactly one of id or name must be set.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the OAuth configuration. Exactly one of id or name must be set; the name must be unique among the organisation's configurations.",
			},
			"endpoint_type": schema.StringAttribute{
				Computed:    true,
				Description: "The service connection type the configuration is for.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The URL of the OAuth provider.",
			},
			"client_id": schema.StringAttribute{
				Computed:    true,
				Description: "The client ID of the OAuth app.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that created the configuration.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the configuration was created (RFC 3339).",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the identity that last modified the configuration.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the configuration was last modified (RFC 3339).",
			},
		},
	}
}

func (d *ServiceEndpointOAuthConfigurationDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *ServiceEndpointOAuthConfigurationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointOAuthConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointOAuthConfigurationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfg, err := d.lookup(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OAuth configuration", err.Error())
		return
	}

	config.ID = types.StringValue(cfg.Id.String())
	config.Name = endpointString(cfg.Name)
	config.EndpointType = endpointString(cfg.EndpointType)
	config.URL = endpointString(cfg.Url)
	config.ClientID = endpointString(cfg.ClientId)
	config.CreatedBy = serviceEndpointOAuthIdentityID(cfg.CreatedBy)
	config.ModifiedBy = serviceEndpointOAuthIdentityID(cfg.ModifiedBy)
	config.CreatedOn = serviceEndpointOAuthTimestamp(cfg.CreatedOn)
	config.ModifiedOn = serviceEndpointOAuthTimestamp(cfg.ModifiedOn)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// lookup finds the configuration by ID or, when the ID is unset, by its unique name.
func (d *ServiceEndpointOAuthConfigurationDataSource) lookup(ctx context.Context, config serviceEndpointOAuthConfigurationDataModel) (*serviceendpoint.OAuthConfiguration, error) {
	if !config.ID.IsNull() && !config.ID.IsUnknown() && config.ID.ValueString() != "" {
		id, err := uuid.Parse(config.ID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("invalid OAuth configuration ID %q: %w", config.ID.ValueString(), err)
		}
		cfg, err := d.client.OAuthConfigurationClient.GetOAuthConfiguration(ctx, oauthconfiguration.GetOAuthConfigurationArgs{ConfigurationId: &id})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, fmt.Errorf("no OAuth configuration with ID %s found", id)
			}
			return nil, fmt.Errorf("reading OAuth configuration %s: %w", id, err)
		}
		if cfg == nil || cfg.Id == nil {
			return nil, fmt.Errorf("no OAuth configuration with ID %s found", id)
		}
		return cfg, nil
	}

	name := config.Name.ValueString()
	all, err := d.client.OAuthConfigurationClient.ListOAuthConfigurations(ctx, oauthconfiguration.ListOAuthConfigurationsArgs{})
	if err != nil {
		return nil, fmt.Errorf("listing OAuth configurations: %w", err)
	}
	var matches []serviceendpoint.OAuthConfiguration
	if all != nil {
		for _, c := range *all {
			if c.Id != nil && c.Name != nil && *c.Name == name {
				matches = append(matches, c)
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no OAuth configuration named %q found", name)
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d OAuth configurations are named %q; look it up by id", len(matches), name)
	}
}
