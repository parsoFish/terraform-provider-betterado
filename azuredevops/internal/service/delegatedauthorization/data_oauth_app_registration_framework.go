package delegatedauthorization

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*OAuthAppRegistrationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OAuthAppRegistrationDataSource)(nil)
)

// OAuthAppRegistrationDataSource is the terraform-plugin-framework
// implementation of the betterado_oauth_app_registration data source.
type OAuthAppRegistrationDataSource struct {
	client *client.AggregatedClient
}

// NewOAuthAppRegistrationDataSource returns a new datasource.DataSource.
func NewOAuthAppRegistrationDataSource() datasource.DataSource {
	return &OAuthAppRegistrationDataSource{}
}

func (d *OAuthAppRegistrationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_app_registration"
}

func oauthAppRegistrationDataString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func oauthAppRegistrationDataSet(description string) schema.SetAttribute {
	return schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: description}
}

func (d *OAuthAppRegistrationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read an OAuth application registration of the organisation by its registration (client) id. The client secret is never returned.",
		Attributes: map[string]schema.Attribute{
			"registration_id": schema.StringAttribute{
				Required:    true,
				Description: "The registration (client) id, a UUID.",
				Validators:  []validator.String{stringvalidator.RegexMatches(oauthAppRegistrationUUIDPattern, "must be a UUID")},
			},
			"id":                                      oauthAppRegistrationDataString("The registration (client) id."),
			"registration_name":                       oauthAppRegistrationDataString("The application name."),
			"registration_description":                oauthAppRegistrationDataString("The application description."),
			"registration_location":                   oauthAppRegistrationDataString("The application website URL."),
			"organization_name":                       oauthAppRegistrationDataString("The name of the organisation that publishes the application."),
			"organization_location":                   oauthAppRegistrationDataString("The URL of the organisation that publishes the application."),
			"registration_logo_secure_location":       oauthAppRegistrationDataString("The URL of the application logo."),
			"registration_privacy_statement_location": oauthAppRegistrationDataString("The URL of the application privacy statement."),
			"registration_terms_of_service_location":  oauthAppRegistrationDataString("The URL of the application terms of service."),
			"redirect_uris":                           oauthAppRegistrationDataSet("The redirect URIs the application may use."),
			"scopes":                                  oauthAppRegistrationDataString("The scopes the application may request, separated by spaces."),
			"response_types":                          oauthAppRegistrationDataString("The response type string."),
			"client_type":                             oauthAppRegistrationDataString("The client type."),
			"public_key":                              oauthAppRegistrationDataString("The certificate data used to authenticate a `mediumTrust` client."),
			"issuer":                                  oauthAppRegistrationDataString("The issuer string."),
			"setup_uri":                               oauthAppRegistrationDataString("The application setup URL."),
			"tenant_ids":                              oauthAppRegistrationDataSet("The tenant ids allowed to use the application."),
			"identity_id":                             oauthAppRegistrationDataString("The identity that owns the registration."),
			"is_valid":                                schema.BoolAttribute{Computed: true, Description: "Whether the service considers the registration valid."},
			"is_well_known":                           schema.BoolAttribute{Computed: true, Description: "Whether the registration is a first-party (well known) application."},
			"access_hash":                             oauthAppRegistrationDataString("The access hash the service computes for the registration."),
			"valid_from":                              oauthAppRegistrationDataString("When the registration became valid (RFC 3339)."),
			"secret_valid_to":                         oauthAppRegistrationDataString("When the current client secret expires (RFC 3339)."),
			"secret_version_id":                       oauthAppRegistrationDataString("The id of the current client secret version."),
		},
	}
}

func (d *OAuthAppRegistrationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *OAuthAppRegistrationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config oauthAppRegistrationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(config.RegistrationID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid registration_id", err.Error())
		return
	}
	reg, err := d.client.OAuthAppRegistrationClient.GetRegistration(ctx, oauthappregistration.GetRegistrationArgs{RegistrationId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("OAuth app registration not found", fmt.Sprintf("no OAuth app registration has the id %s: %s", id, err))
			return
		}
		resp.Diagnostics.AddError("Error reading OAuth app registration", err.Error())
		return
	}
	if reg == nil || reg.RegistrationId == nil {
		resp.Diagnostics.AddError("OAuth app registration not found", fmt.Sprintf("the service returned no registration for id %s", id))
		return
	}
	state, diags := oauthAppRegistrationFromAPI(reg, oauthAppRegistrationModel{})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
