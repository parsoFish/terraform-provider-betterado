package delegatedauthorization

import (
	"context"
	"fmt"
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

// oauthAppRegistrationClientTypes are the client types the service defines.
var oauthAppRegistrationClientTypes = []string{
	string(delegatedauthorization.ClientTypeValues.Confidential),
	string(delegatedauthorization.ClientTypeValues.Public),
	string(delegatedauthorization.ClientTypeValues.MediumTrust),
	string(delegatedauthorization.ClientTypeValues.HighTrust),
	string(delegatedauthorization.ClientTypeValues.FullTrust),
	string(delegatedauthorization.ClientTypeValues.Application),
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

// oauthAppRegistrationSettle builds the state after a write: a value the
// configuration fixed stays as planned, everything the plan left unknown comes
// from the registration the write returned, and the server-assigned
// attributes always do.
func oauthAppRegistrationSettle(plan oauthAppRegistrationModel, reg *delegatedauthorization.Registration) (oauthAppRegistrationModel, diag.Diagnostics) {
	m, diags := oauthAppRegistrationFromAPI(reg, oauthAppRegistrationModel{})
	keepString := func(planned types.String, fromAPI *types.String) {
		if !planned.IsUnknown() {
			*fromAPI = planned
		}
	}
	keepString(plan.RegistrationName, &m.RegistrationName)
	keepString(plan.RegistrationDescription, &m.RegistrationDescription)
	keepString(plan.RegistrationLocation, &m.RegistrationLocation)
	keepString(plan.OrganizationName, &m.OrganizationName)
	keepString(plan.OrganizationLocation, &m.OrganizationLocation)
	keepString(plan.RegistrationLogoSecureLocation, &m.RegistrationLogoSecureLocation)
	keepString(plan.RegistrationPrivacyStatementLocation, &m.RegistrationPrivacyStatementLocation)
	keepString(plan.RegistrationTermsOfServiceLocation, &m.RegistrationTermsOfServiceLocation)
	keepString(plan.Scopes, &m.Scopes)
	keepString(plan.ResponseTypes, &m.ResponseTypes)
	keepString(plan.ClientType, &m.ClientType)
	keepString(plan.PublicKey, &m.PublicKey)
	keepString(plan.Issuer, &m.Issuer)
	keepString(plan.SetupURI, &m.SetupURI)
	if !plan.RedirectURIs.IsUnknown() {
		m.RedirectURIs = plan.RedirectURIs
	}
	if !plan.TenantIDs.IsUnknown() {
		m.TenantIDs = plan.TenantIDs
	}
	return m, diags
}

func oauthAppRegistrationPlannedString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func oauthAppRegistrationPlannedStrings(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var out []string
	diags := set.ElementsAs(ctx, &out, false)
	return out, diags
}

// oauthAppRegistrationExpand builds the request body from the plan: only
// values the plan holds are sent. id is set for an update.
func oauthAppRegistrationExpand(ctx context.Context, plan oauthAppRegistrationModel, id *uuid.UUID) (*delegatedauthorization.Registration, diag.Diagnostics) {
	var diags diag.Diagnostics
	reg := &delegatedauthorization.Registration{
		RegistrationId:                       id,
		RegistrationName:                     oauthAppRegistrationPlannedString(plan.RegistrationName),
		RegistrationDescription:              oauthAppRegistrationPlannedString(plan.RegistrationDescription),
		RegistrationLocation:                 oauthAppRegistrationPlannedString(plan.RegistrationLocation),
		OrganizationName:                     oauthAppRegistrationPlannedString(plan.OrganizationName),
		OrganizationLocation:                 oauthAppRegistrationPlannedString(plan.OrganizationLocation),
		RegistrationLogoSecureLocation:       oauthAppRegistrationPlannedString(plan.RegistrationLogoSecureLocation),
		RegistrationPrivacyStatementLocation: oauthAppRegistrationPlannedString(plan.RegistrationPrivacyStatementLocation),
		RegistrationTermsOfServiceLocation:   oauthAppRegistrationPlannedString(plan.RegistrationTermsOfServiceLocation),
		Scopes:                               oauthAppRegistrationPlannedString(plan.Scopes),
		ResponseTypes:                        oauthAppRegistrationPlannedString(plan.ResponseTypes),
		PublicKey:                            oauthAppRegistrationPlannedString(plan.PublicKey),
		Issuer:                               oauthAppRegistrationPlannedString(plan.Issuer),
		SetupUri:                             oauthAppRegistrationPlannedString(plan.SetupURI),
	}
	if s := oauthAppRegistrationPlannedString(plan.ClientType); s != nil {
		ct := delegatedauthorization.ClientType(*s)
		reg.ClientType = &ct
	}
	redirects, d := oauthAppRegistrationPlannedStrings(ctx, plan.RedirectURIs)
	diags.Append(d...)
	if redirects != nil {
		reg.RedirectUris = &redirects
	}
	tenants, d := oauthAppRegistrationPlannedStrings(ctx, plan.TenantIDs)
	diags.Append(d...)
	if tenants != nil {
		ids := make([]uuid.UUID, 0, len(tenants))
		for _, t := range tenants {
			parsed, err := uuid.Parse(t)
			if err != nil {
				diags.AddError("Invalid tenant id", fmt.Sprintf("tenant_ids element %q is not a UUID: %s", t, err))
				continue
			}
			ids = append(ids, parsed)
		}
		reg.TenantIds = &ids
	}
	return reg, diags
}

// oauthAppRegistrationMatchesPlan reports whether a registration read from the
// service already holds every value the plan fixed. It decides whether a read
// taken after a write still shows the old registration.
func oauthAppRegistrationMatchesPlan(ctx context.Context, plan oauthAppRegistrationModel, reg *delegatedauthorization.Registration) bool {
	if reg == nil {
		return false
	}
	got, diags := oauthAppRegistrationFromAPI(reg, plan)
	if diags.HasError() {
		return false
	}
	pairs := [][2]types.String{
		{plan.RegistrationName, got.RegistrationName},
		{plan.RegistrationDescription, got.RegistrationDescription},
		{plan.RegistrationLocation, got.RegistrationLocation},
		{plan.OrganizationName, got.OrganizationName},
		{plan.OrganizationLocation, got.OrganizationLocation},
		{plan.RegistrationLogoSecureLocation, got.RegistrationLogoSecureLocation},
		{plan.RegistrationPrivacyStatementLocation, got.RegistrationPrivacyStatementLocation},
		{plan.RegistrationTermsOfServiceLocation, got.RegistrationTermsOfServiceLocation},
		{plan.Scopes, got.Scopes},
		{plan.ResponseTypes, got.ResponseTypes},
		{plan.ClientType, got.ClientType},
		{plan.PublicKey, got.PublicKey},
		{plan.Issuer, got.Issuer},
		{plan.SetupURI, got.SetupURI},
	}
	for _, p := range pairs {
		if p[0].IsNull() || p[0].IsUnknown() {
			continue
		}
		if p[0].ValueString() != p[1].ValueString() {
			return false
		}
	}
	for _, s := range [][2]types.Set{{plan.RedirectURIs, got.RedirectURIs}, {plan.TenantIDs, got.TenantIDs}} {
		if s[0].IsNull() || s[0].IsUnknown() {
			continue
		}
		if !s[0].Equal(s[1]) {
			return false
		}
	}
	return true
}
