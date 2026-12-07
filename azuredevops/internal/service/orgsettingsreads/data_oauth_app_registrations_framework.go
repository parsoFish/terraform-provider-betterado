package orgsettingsreads

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	readsclient "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgsettingsreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*OAuthAppRegistrationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*OAuthAppRegistrationsDataSource)(nil)
)

// NewOAuthAppRegistrationsDataSource is the constructor for the framework provider.
func NewOAuthAppRegistrationsDataSource() datasource.DataSource {
	return &OAuthAppRegistrationsDataSource{}
}

// OAuthAppRegistrationsDataSource is the terraform-plugin-framework
// implementation of the betterado_oauth_app_registrations data source: every
// OAuth application registration of the organisation. The client secret is
// never returned.
type OAuthAppRegistrationsDataSource struct {
	client *client.AggregatedClient
}

type orgSettingsReadsRegistrationsModel struct {
	ID            types.String                        `tfsdk:"id"`
	Registrations []orgSettingsReadsRegistrationEntry `tfsdk:"registrations"`
}

type orgSettingsReadsRegistrationEntry struct {
	RegistrationID                       types.String `tfsdk:"registration_id"`
	RegistrationName                     types.String `tfsdk:"registration_name"`
	RegistrationDescription              types.String `tfsdk:"registration_description"`
	RegistrationLocation                 types.String `tfsdk:"registration_location"`
	RegistrationLogoSecureLocation       types.String `tfsdk:"registration_logo_secure_location"`
	RegistrationPrivacyStatementLocation types.String `tfsdk:"registration_privacy_statement_location"`
	RegistrationTermsOfServiceLocation   types.String `tfsdk:"registration_terms_of_service_location"`
	OrganizationName                     types.String `tfsdk:"organization_name"`
	OrganizationLocation                 types.String `tfsdk:"organization_location"`
	RedirectURIs                         types.List   `tfsdk:"redirect_uris"`
	Scopes                               types.String `tfsdk:"scopes"`
	ResponseTypes                        types.String `tfsdk:"response_types"`
	ClientType                           types.String `tfsdk:"client_type"`
	PublicKey                            types.String `tfsdk:"public_key"`
	Issuer                               types.String `tfsdk:"issuer"`
	SetupURI                             types.String `tfsdk:"setup_uri"`
	TenantIDs                            types.List   `tfsdk:"tenant_ids"`
	IdentityID                           types.String `tfsdk:"identity_id"`
	IsValid                              types.Bool   `tfsdk:"is_valid"`
	IsWellKnown                          types.Bool   `tfsdk:"is_well_known"`
	AccessHash                           types.String `tfsdk:"access_hash"`
	ValidFrom                            types.String `tfsdk:"valid_from"`
	SecretValidTo                        types.String `tfsdk:"secret_valid_to"`
	SecretVersionID                      types.String `tfsdk:"secret_version_id"`
}

func (d *OAuthAppRegistrationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_app_registrations"
}

func orgSettingsReadsComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *OAuthAppRegistrationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the OAuth application registrations of the organisation. The client secret of a registration is never returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The organisation URL the registrations were read from.",
			},
			"registrations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The registrations, ordered by `registration_id`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"registration_id":                         orgSettingsReadsComputedString("The registration (client) id."),
						"registration_name":                       orgSettingsReadsComputedString("The application name."),
						"registration_description":                orgSettingsReadsComputedString("The application description."),
						"registration_location":                   orgSettingsReadsComputedString("The application website URL."),
						"registration_logo_secure_location":       orgSettingsReadsComputedString("The URL of the application logo."),
						"registration_privacy_statement_location": orgSettingsReadsComputedString("The URL of the application privacy statement."),
						"registration_terms_of_service_location":  orgSettingsReadsComputedString("The URL of the application terms of service."),
						"organization_name":                       orgSettingsReadsComputedString("The name of the organisation that publishes the application."),
						"organization_location":                   orgSettingsReadsComputedString("The URL of the organisation that publishes the application."),
						"redirect_uris":                           schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The redirect URIs the application may use, sorted."},
						"scopes":                                  orgSettingsReadsComputedString("The scopes the application may request, separated by spaces."),
						"response_types":                          orgSettingsReadsComputedString("The response types the application may use."),
						"client_type":                             orgSettingsReadsComputedString("The client type, for example `confidential` or `public`."),
						"public_key":                              orgSettingsReadsComputedString("The certificate data used to authenticate a `mediumTrust` client."),
						"issuer":                                  orgSettingsReadsComputedString("The issuer string."),
						"setup_uri":                               orgSettingsReadsComputedString("The application setup URL."),
						"tenant_ids":                              schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The tenant ids allowed to use the application, sorted."},
						"identity_id":                             orgSettingsReadsComputedString("The identity that owns the registration."),
						"is_valid":                                schema.BoolAttribute{Computed: true, Description: "Whether the service considers the registration valid."},
						"is_well_known":                           schema.BoolAttribute{Computed: true, Description: "Whether the registration is a first-party (well known) application."},
						"access_hash":                             orgSettingsReadsComputedString("The access hash the service computes for the registration."),
						"valid_from":                              orgSettingsReadsComputedString("When the registration became valid."),
						"secret_valid_to":                         orgSettingsReadsComputedString("When the current client secret expires."),
						"secret_version_id":                       orgSettingsReadsComputedString("The id of the current client secret version."),
					},
				},
			},
		},
	}
}

func (d *OAuthAppRegistrationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = orgSettingsReadsConfigure(req, resp)
}

func orgSettingsReadsRegistrationEntryOf(ctx context.Context, r readsclient.OAuthAppRegistration) (orgSettingsReadsRegistrationEntry, diag.Diagnostics) {
	var diags diag.Diagnostics
	redirects, redirectDiags := types.ListValueFrom(ctx, types.StringType, r.RedirectURIs)
	diags.Append(redirectDiags...)
	tenants, tenantDiags := types.ListValueFrom(ctx, types.StringType, r.TenantIDs)
	diags.Append(tenantDiags...)
	return orgSettingsReadsRegistrationEntry{
		RegistrationID:                       types.StringValue(r.RegistrationID),
		RegistrationName:                     types.StringValue(r.RegistrationName),
		RegistrationDescription:              types.StringValue(r.RegistrationDescription),
		RegistrationLocation:                 types.StringValue(r.RegistrationLocation),
		RegistrationLogoSecureLocation:       types.StringValue(r.RegistrationLogoSecureLocation),
		RegistrationPrivacyStatementLocation: types.StringValue(r.RegistrationPrivacyStatementLocation),
		RegistrationTermsOfServiceLocation:   types.StringValue(r.RegistrationTermsOfServiceLocation),
		OrganizationName:                     types.StringValue(r.OrganizationName),
		OrganizationLocation:                 types.StringValue(r.OrganizationLocation),
		RedirectURIs:                         redirects,
		Scopes:                               types.StringValue(r.Scopes),
		ResponseTypes:                        types.StringValue(r.ResponseTypes),
		ClientType:                           types.StringValue(r.ClientType),
		PublicKey:                            types.StringValue(r.PublicKey),
		Issuer:                               types.StringValue(r.Issuer),
		SetupURI:                             types.StringValue(r.SetupURI),
		TenantIDs:                            tenants,
		IdentityID:                           types.StringValue(r.IdentityID),
		IsValid:                              types.BoolValue(r.IsValid),
		IsWellKnown:                          types.BoolValue(r.IsWellKnown),
		AccessHash:                           types.StringValue(r.AccessHash),
		ValidFrom:                            types.StringValue(r.ValidFrom),
		SecretValidTo:                        types.StringValue(r.SecretValidTo),
		SecretVersionID:                      types.StringValue(r.SecretVersionID),
	}, diags
}

func (d *OAuthAppRegistrationsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OrgSettingsReadsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	found, err := d.client.OrgSettingsReadsClient.ListOAuthAppRegistrations(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OAuth application registrations", err.Error())
		return
	}

	registrations := make([]orgSettingsReadsRegistrationEntry, 0, len(found))
	for _, r := range found {
		entry, diags := orgSettingsReadsRegistrationEntryOf(ctx, r)
		resp.Diagnostics.Append(diags...)
		registrations = append(registrations, entry)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	sort.SliceStable(registrations, func(i, j int) bool {
		return registrations[i].RegistrationID.ValueString() < registrations[j].RegistrationID.ValueString()
	})

	state := orgSettingsReadsRegistrationsModel{ID: types.StringValue(d.client.OrganizationURL), Registrations: registrations}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
