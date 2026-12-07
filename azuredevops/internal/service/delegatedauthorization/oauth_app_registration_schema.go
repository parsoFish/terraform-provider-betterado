package delegatedauthorization

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	oauthAppRegistrationURLPattern    = regexp.MustCompile(`^https?://\S+$`)
	oauthAppRegistrationRedirectRegex = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:\S+$`)
	oauthAppRegistrationScopesPattern = regexp.MustCompile(`^\S+( \S+)*$`)
	oauthAppRegistrationUUIDPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func oauthAppRegistrationURLValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(oauthAppRegistrationURLPattern, "must be an absolute http or https URL")}
}

// oauthAppRegistrationOptionalAttr is an optional string the service stores as
// given. It is also computed so a value the service reports for an unset field
// never conflicts with the plan; removing it from the configuration keeps the
// stored value.
func oauthAppRegistrationOptionalAttr(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		Validators:    validators,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func oauthAppRegistrationComputedStringAttr(description string, stable bool) schema.StringAttribute {
	a := schema.StringAttribute{Computed: true, Description: description}
	if stable {
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	}
	return a
}

func oauthAppRegistrationSchema() schema.Schema {
	return schema.Schema{
		Description: "Manages an OAuth application registration of the organisation (the Azure DevOps OAuth " +
			"client, `DelegatedAuth/Registration`). The client secret the service mints on creation is never " +
			"stored in state or exposed. Microsoft has announced the retirement of Azure DevOps OAuth app " +
			"registration: whether the service still accepts new registrations is not guaranteed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The registration (client) id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registration_id": oauthAppRegistrationComputedStringAttr("The server-assigned registration (client) id; the same as `id`.", true),
			"registration_name": schema.StringAttribute{
				Required:    true,
				Description: "The application name.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"registration_description": oauthAppRegistrationOptionalAttr("The application description."),
			"registration_location": oauthAppRegistrationOptionalAttr(
				"The application website URL.", oauthAppRegistrationURLValidators()...,
			),
			"organization_name": oauthAppRegistrationOptionalAttr("The name of the organisation that publishes the application."),
			"organization_location": oauthAppRegistrationOptionalAttr(
				"The URL of the organisation that publishes the application.", oauthAppRegistrationURLValidators()...,
			),
			"registration_logo_secure_location": oauthAppRegistrationOptionalAttr(
				"The URL of the application logo.", oauthAppRegistrationURLValidators()...,
			),
			"registration_privacy_statement_location": oauthAppRegistrationOptionalAttr(
				"The URL of the application privacy statement.", oauthAppRegistrationURLValidators()...,
			),
			"registration_terms_of_service_location": oauthAppRegistrationOptionalAttr(
				"The URL of the application terms of service.", oauthAppRegistrationURLValidators()...,
			),
			"redirect_uris": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The redirect URIs the application may use. Each is an absolute URI with a scheme.",
				Validators: []validator.Set{setvalidator.ValueStringsAre(
					stringvalidator.RegexMatches(oauthAppRegistrationRedirectRegex, "must be an absolute URI with a scheme"),
				)},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"scopes": oauthAppRegistrationOptionalAttr(
				"The scopes the application may request, separated by single spaces, for example `vso.work vso.code`.",
				stringvalidator.RegexMatches(oauthAppRegistrationScopesPattern, "must be scope names separated by single spaces"),
			),
			"response_types": oauthAppRegistrationOptionalAttr("The response type string.", stringvalidator.LengthAtLeast(1)),
			"client_type": oauthAppRegistrationOptionalAttr(
				"The client type: one of `confidential`, `public`, `mediumTrust`, `highTrust`, `fullTrust` or `application`.",
				stringvalidator.OneOf(oauthAppRegistrationClientTypes...),
			),
			"public_key": oauthAppRegistrationOptionalAttr(
				"The certificate data (base64, optionally PEM armoured) used to authenticate a `mediumTrust` client.",
				oauthAppRegistrationPublicKeyValidator{},
			),
			"issuer": oauthAppRegistrationOptionalAttr("The issuer string.", stringvalidator.LengthAtLeast(1)),
			"setup_uri": oauthAppRegistrationOptionalAttr(
				"The application setup URL.", oauthAppRegistrationURLValidators()...,
			),
			"tenant_ids": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tenant ids allowed to use the application, as UUIDs.",
				Validators: []validator.Set{setvalidator.ValueStringsAre(
					stringvalidator.RegexMatches(oauthAppRegistrationUUIDPattern, "must be a UUID"),
				)},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"identity_id": oauthAppRegistrationComputedStringAttr("The identity that owns the registration.", true),
			"is_valid": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service considers the registration valid.",
			},
			"is_well_known": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the registration is a first-party (well known) application.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"access_hash":       oauthAppRegistrationComputedStringAttr("The access hash the service computes for the registration.", false),
			"valid_from":        oauthAppRegistrationComputedStringAttr("When the registration became valid (RFC 3339).", true),
			"secret_valid_to":   oauthAppRegistrationComputedStringAttr("When the current client secret expires (RFC 3339), a rotation signal.", false),
			"secret_version_id": oauthAppRegistrationComputedStringAttr("The id of the current client secret version.", false),
		},
	}
}
