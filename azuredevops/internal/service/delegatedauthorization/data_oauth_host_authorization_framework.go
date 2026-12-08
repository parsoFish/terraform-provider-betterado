package delegatedauthorization

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*OAuthHostAuthorizationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OAuthHostAuthorizationDataSource)(nil)
)

// OAuthHostAuthorizationDataSource is the terraform-plugin-framework
// implementation of the betterado_oauth_host_authorization data source.
type OAuthHostAuthorizationDataSource struct {
	client *client.AggregatedClient
}

// NewOAuthHostAuthorizationDataSource returns a new datasource.DataSource.
func NewOAuthHostAuthorizationDataSource() datasource.DataSource {
	return &OAuthHostAuthorizationDataSource{}
}

func (d *OAuthHostAuthorizationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_host_authorization"
}

func (d *OAuthHostAuthorizationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidCheck := []validator.String{
		validate.UUIDStringCanonical(),
		stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("registration_id")),
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the authorization of the organisation for an OAuth app registration, by its own ID or by the registration it authorizes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (UUID) of the host authorization. Set this or registration_id.",
				Validators:  uuidCheck,
			},
			"registration_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (UUID) of the OAuth app registration the organisation is authorized for. Set this or id.",
				Validators:  uuidCheck,
			},
			"host_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID (UUID) of the host, the organisation, that is authorized.",
			},
			"is_valid": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service holds the authorization as valid.",
			},
		},
	}
}

func (d *OAuthHostAuthorizationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *OAuthHostAuthorizationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OAuthHostAuthorizationClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config oauthHostAuthorizationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var match func(delegatedauthorization.HostAuthorization) bool
	var wanted string
	if !config.ID.IsNull() {
		id, err := uuid.Parse(config.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid host authorization ID", err.Error())
			return
		}
		match, wanted = oauthHostAuthorizationByID(id), "id "+id.String()
	} else {
		id, err := uuid.Parse(config.RegistrationID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("registration_id"), "Invalid registration ID", err.Error())
			return
		}
		match, wanted = oauthHostAuthorizationByRegistration(id), "registration "+id.String()
	}

	item, err := oauthHostAuthorizationFind(ctx, d.client.OAuthHostAuthorizationClient, match)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization", err.Error())
		return
	}
	if item == nil {
		resp.Diagnostics.AddError("OAuth host authorization not found",
			fmt.Sprintf("the organization holds no host authorization with %s", wanted))
		return
	}
	state, err := oauthHostAuthorizationFromAPI(*item, config.RegistrationID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the host authorization", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
