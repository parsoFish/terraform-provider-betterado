package location

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ConnectionDataDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ConnectionDataDataSource)(nil)
)

// connectionDataConnectOptions are the values the connectOptions query
// parameter accepts, spelled as the REST reference spells them (the SDK
// constants are lower-camel, which the service also takes but the docs do not
// show).
var connectionDataConnectOptions = []string{
	"None",
	"IncludeServices",
	"IncludeLastUserAccess",
	"IncludeInheritedDefinitionsOnly",
	"IncludeNonInheritedDefinitionsOnly",
}

// ConnectionDataDataSource is the terraform-plugin-framework implementation of
// the betterado_connection_data data source (GET {org}/_apis/connectionData).
type ConnectionDataDataSource struct {
	client *client.AggregatedClient
}

// NewConnectionDataDataSource returns a new datasource.DataSource.
func NewConnectionDataDataSource() datasource.DataSource {
	return &ConnectionDataDataSource{}
}

// connectionDataModel is the Terraform state model for betterado_connection_data.
type connectionDataModel struct {
	ID                              types.String `tfsdk:"id"`
	ConnectOptions                  types.String `tfsdk:"connect_options"`
	LastChangeID64                  types.Int64  `tfsdk:"last_change_id64"`
	InstanceID                      types.String `tfsdk:"instance_id"`
	DeploymentID                    types.String `tfsdk:"deployment_id"`
	DeploymentType                  types.String `tfsdk:"deployment_type"`
	LastUserAccess                  types.String `tfsdk:"last_user_access"`
	WebApplicationRelativeDirectory types.String `tfsdk:"web_application_relative_directory"`
	AuthenticatedUser               types.Object `tfsdk:"authenticated_user"`
	AuthorizedUser                  types.Object `tfsdk:"authorized_user"`
	LocationServiceData             types.Object `tfsdk:"location_service_data"`
}

func (d *ConnectionDataDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_connection_data"
}

func (d *ConnectionDataDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the connection data of the Azure DevOps organization " +
			"(`GET {org}/_apis/connectionData`): the instance and deployment identifiers, the identity the " +
			"request was made as, and the location service data.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The instance id of the organization host.",
			},
			"connect_options": schema.StringAttribute{
				Optional: true,
				Description: "What the service returns besides the defaults. One of `None`, `IncludeServices` " +
					"(adds the access mappings), `IncludeLastUserAccess`, `IncludeInheritedDefinitionsOnly` or " +
					"`IncludeNonInheritedDefinitionsOnly`. Leave unset for the service default.",
				Validators: []validator.String{stringvalidator.OneOf(connectionDataConnectOptions...)},
			},
			"last_change_id64": schema.Int64Attribute{
				Optional:    true,
				Description: "The non-truncated 64-bit change id of the location service data the caller already holds.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"instance_id": schema.StringAttribute{
				Computed:    true,
				Description: "The instance id of the organization host.",
			},
			"deployment_id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the server deployment.",
			},
			"deployment_type": schema.StringAttribute{
				Computed:    true,
				Description: "The deployment type of the server: `hosted` or `onPremises`.",
			},
			"last_user_access": schema.StringAttribute{
				Computed:    true,
				Description: "The last user access of the instance, as an RFC 3339 timestamp. Set only when `connect_options` is `IncludeLastUserAccess` and the service returns it.",
			},
			"web_application_relative_directory": schema.StringAttribute{
				Computed:    true,
				Description: "The virtual directory of the host. Null when the service does not return it.",
			},
			"authenticated_user": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity that authenticated the request.",
				Attributes:  connectionDataIdentityAttributes(),
			},
			"authorized_user": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The identity the request was authorized as.",
				Attributes:  connectionDataIdentityAttributes(),
			},
			"location_service_data": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The data the location service holds.",
				Attributes: map[string]schema.Attribute{
					"default_access_mapping_moniker": schema.StringAttribute{
						Computed:    true,
						Description: "The moniker of the default access mapping of the server.",
					},
					"last_change_id64": schema.Int64Attribute{
						Computed:    true,
						Description: "The 64-bit id of the last change that took place on the server.",
					},
					"service_owner": schema.StringAttribute{
						Computed:    true,
						Description: "The id of the deployment that hosts this location data.",
					},
					"service_definitions": schema.ListNestedAttribute{
						Computed: true,
						Description: "The service definitions of the location service (the same fields as `betterado_location_service_definitions`), sorted by service type and identifier. " +
							"The service returns them only when `connect_options` is `IncludeServices`.",
						NestedObject: schema.NestedAttributeObject{Attributes: serviceDefinitionDSItemAttributes()},
					},
					"access_mappings": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The access mappings of the server. The service returns them only when `connect_options` is `IncludeServices`.",
						NestedObject: schema.NestedAttributeObject{
							Attributes: connectionDataAccessMappingAttributes(),
						},
					},
				},
			},
		},
	}
}

func connectionDataIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                  schema.StringAttribute{Computed: true, Description: "The identity id (storage key, also called VSID)."},
		"descriptor":          schema.StringAttribute{Computed: true, Description: "The identity descriptor."},
		"custom_display_name": schema.StringAttribute{Computed: true, Description: "The custom display name of the identity, if any."},
		"is_active":           schema.BoolAttribute{Computed: true, Description: "Whether the identity has a membership in any group of the organization."},
		"is_container":        schema.BoolAttribute{Computed: true, Description: "Whether the identity is a group. Null when the service does not return it."},
		"master_id":           schema.StringAttribute{Computed: true, Description: "The master id of the identity. Null when the service does not return it."},
		"member_ids": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The ids of the members of the identity (groups only). Null when the service does not return them.",
		},
		"member_of": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The descriptors of the groups the identity is a member of. Null when the service does not return them.",
		},
		"members": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The descriptors of the members of the identity (groups only). Null when the service does not return them.",
		},
		"meta_type_id": schema.Int64Attribute{Computed: true, Description: "The meta type id of the identity."},
		"properties": schema.MapAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The string properties of the identity (for example `Account`). Null when the service does not return them.",
		},
		"provider_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity as given by the source identity provider."},
		"resource_version":      schema.Int64Attribute{Computed: true, Description: "The resource version of the identity."},
		"social_descriptor":     schema.StringAttribute{Computed: true, Description: "The social descriptor of the identity. Null when the service does not return it."},
		"subject_descriptor":    schema.StringAttribute{Computed: true, Description: "The subject descriptor of the identity (its Graph descriptor)."},
		"unique_user_id":        schema.Int64Attribute{Computed: true, Description: "The unique user id of the identity. Null when the service does not return it."},
	}
}

func connectionDataAccessMappingAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"access_point":      schema.StringAttribute{Computed: true, Description: "The access point (base URL) of the mapping."},
		"display_name":      schema.StringAttribute{Computed: true, Description: "The display name of the mapping."},
		"moniker":           schema.StringAttribute{Computed: true, Description: "The moniker of the mapping."},
		"service_owner":     schema.StringAttribute{Computed: true, Description: "The id of the service that owns the mapping."},
		"virtual_directory": schema.StringAttribute{Computed: true, Description: "The part of the mapping that applies context after the access point."},
	}
}

func (d *ConnectionDataDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *ConnectionDataDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config connectionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := location.GetConnectionDataArgs{}
	if !config.ConnectOptions.IsNull() && !config.ConnectOptions.IsUnknown() {
		opts := webapi.ConnectOptions(config.ConnectOptions.ValueString())
		args.ConnectOptions = &opts
	}
	if !config.LastChangeID64.IsNull() && !config.LastChangeID64.IsUnknown() {
		v := uint64(config.LastChangeID64.ValueInt64()) //nolint:gosec // validated >= 0 by the schema
		args.LastChangeId64 = &v
	}

	data, err := d.client.LocationClient.GetConnectionData(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("reading connection data", err.Error())
		return
	}
	if data == nil {
		resp.Diagnostics.AddError("reading connection data", "the service returned an empty response")
		return
	}

	state, diags := flattenConnectionData(ctx, data, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
