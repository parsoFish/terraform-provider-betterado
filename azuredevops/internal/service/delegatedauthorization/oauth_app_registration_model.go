package delegatedauthorization

import (
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
)

// oauthAppRegistrationModel is the state of an OAuth application registration.
// It is the resource's model; the data source reads the same attributes.
type oauthAppRegistrationModel struct {
	ID                                   types.String `tfsdk:"id"`
	RegistrationID                       types.String `tfsdk:"registration_id"`
	RegistrationName                     types.String `tfsdk:"registration_name"`
	RegistrationDescription              types.String `tfsdk:"registration_description"`
	RegistrationLocation                 types.String `tfsdk:"registration_location"`
	OrganizationName                     types.String `tfsdk:"organization_name"`
	OrganizationLocation                 types.String `tfsdk:"organization_location"`
	RegistrationLogoSecureLocation       types.String `tfsdk:"registration_logo_secure_location"`
	RegistrationPrivacyStatementLocation types.String `tfsdk:"registration_privacy_statement_location"`
	RegistrationTermsOfServiceLocation   types.String `tfsdk:"registration_terms_of_service_location"`
	RedirectURIs                         types.Set    `tfsdk:"redirect_uris"`
	Scopes                               types.String `tfsdk:"scopes"`
	ResponseTypes                        types.String `tfsdk:"response_types"`
	ClientType                           types.String `tfsdk:"client_type"`
	PublicKey                            types.String `tfsdk:"public_key"`
	Issuer                               types.String `tfsdk:"issuer"`
	SetupURI                             types.String `tfsdk:"setup_uri"`
	TenantIDs                            types.Set    `tfsdk:"tenant_ids"`
	IdentityID                           types.String `tfsdk:"identity_id"`
	IsValid                              types.Bool   `tfsdk:"is_valid"`
	IsWellKnown                          types.Bool   `tfsdk:"is_well_known"`
	AccessHash                           types.String `tfsdk:"access_hash"`
	ValidFrom                            types.String `tfsdk:"valid_from"`
	SecretValidTo                        types.String `tfsdk:"secret_valid_to"`
	SecretVersionID                      types.String `tfsdk:"secret_version_id"`
}

// oauthAppRegistrationOptionalString is the value of an optional string
// attribute read from the service. The service reports an unset field as
// absent or empty; an attribute that was null stays null then.
func oauthAppRegistrationOptionalString(api *string, prior types.String) types.String {
	if api == nil || *api == "" {
		if prior.IsNull() || prior.IsUnknown() {
			return types.StringNull()
		}
		return types.StringValue("")
	}
	return types.StringValue(*api)
}

// oauthAppRegistrationComputedString is a server-assigned string: null when absent.
func oauthAppRegistrationComputedString(api *string) types.String {
	if api == nil {
		return types.StringNull()
	}
	return types.StringValue(*api)
}

func oauthAppRegistrationComputedBool(api *bool) types.Bool {
	if api == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*api)
}

func oauthAppRegistrationComputedUUID(api *uuid.UUID) types.String {
	if api == nil {
		return types.StringNull()
	}
	return types.StringValue(api.String())
}

func oauthAppRegistrationComputedTime(api *azuredevops.Time) types.String {
	if api == nil || api.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(api.Time.UTC().Format(time.RFC3339))
}

// oauthAppRegistrationStringSet is an optional set of strings read from the
// service; an empty list stays null when the attribute was null.
func oauthAppRegistrationStringSet(values []string, prior types.Set) (types.Set, diag.Diagnostics) {
	if len(values) == 0 && (prior.IsNull() || prior.IsUnknown()) {
		return types.SetNull(types.StringType), nil
	}
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValue(types.StringType, elems)
}

// oauthAppRegistrationFromAPI builds the full model from what the service
// holds. prior supplies only the null-versus-empty distinction of optional
// attributes.
func oauthAppRegistrationFromAPI(reg *delegatedauthorization.Registration, prior oauthAppRegistrationModel) (oauthAppRegistrationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := oauthAppRegistrationModel{
		ID:                                   oauthAppRegistrationComputedUUID(reg.RegistrationId),
		RegistrationID:                       oauthAppRegistrationComputedUUID(reg.RegistrationId),
		RegistrationName:                     oauthAppRegistrationComputedString(reg.RegistrationName),
		RegistrationDescription:              oauthAppRegistrationOptionalString(reg.RegistrationDescription, prior.RegistrationDescription),
		RegistrationLocation:                 oauthAppRegistrationOptionalString(reg.RegistrationLocation, prior.RegistrationLocation),
		OrganizationName:                     oauthAppRegistrationOptionalString(reg.OrganizationName, prior.OrganizationName),
		OrganizationLocation:                 oauthAppRegistrationOptionalString(reg.OrganizationLocation, prior.OrganizationLocation),
		RegistrationLogoSecureLocation:       oauthAppRegistrationOptionalString(reg.RegistrationLogoSecureLocation, prior.RegistrationLogoSecureLocation),
		RegistrationPrivacyStatementLocation: oauthAppRegistrationOptionalString(reg.RegistrationPrivacyStatementLocation, prior.RegistrationPrivacyStatementLocation),
		RegistrationTermsOfServiceLocation:   oauthAppRegistrationOptionalString(reg.RegistrationTermsOfServiceLocation, prior.RegistrationTermsOfServiceLocation),
		Scopes:                               oauthAppRegistrationOptionalString(reg.Scopes, prior.Scopes),
		ResponseTypes:                        oauthAppRegistrationOptionalString(reg.ResponseTypes, prior.ResponseTypes),
		PublicKey:                            oauthAppRegistrationOptionalString(reg.PublicKey, prior.PublicKey),
		Issuer:                               oauthAppRegistrationOptionalString(reg.Issuer, prior.Issuer),
		SetupURI:                             oauthAppRegistrationOptionalString(reg.SetupUri, prior.SetupURI),
		IdentityID:                           oauthAppRegistrationComputedUUID(reg.IdentityId),
		IsValid:                              oauthAppRegistrationComputedBool(reg.IsValid),
		IsWellKnown:                          oauthAppRegistrationComputedBool(reg.IsWellKnown),
		AccessHash:                           oauthAppRegistrationComputedString(reg.AccessHash),
		ValidFrom:                            oauthAppRegistrationComputedTime(reg.ValidFrom),
		SecretValidTo:                        oauthAppRegistrationComputedTime(reg.SecretValidTo),
		SecretVersionID:                      oauthAppRegistrationComputedUUID(reg.SecretVersionId),
	}
	var clientType *string
	if reg.ClientType != nil {
		s := string(*reg.ClientType)
		clientType = &s
	}
	m.ClientType = oauthAppRegistrationOptionalString(clientType, prior.ClientType)

	var redirects []string
	if reg.RedirectUris != nil {
		redirects = *reg.RedirectUris
	}
	var d diag.Diagnostics
	m.RedirectURIs, d = oauthAppRegistrationStringSet(redirects, prior.RedirectURIs)
	diags.Append(d...)

	var tenants []string
	if reg.TenantIds != nil {
		for _, id := range *reg.TenantIds {
			tenants = append(tenants, id.String())
		}
	}
	m.TenantIDs, d = oauthAppRegistrationStringSet(tenants, prior.TenantIDs)
	diags.Append(d...)
	return m, diags
}
