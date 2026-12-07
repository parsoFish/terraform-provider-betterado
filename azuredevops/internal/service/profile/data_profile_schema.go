package profile

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// profileIDPattern matches what the Profiles route accepts as an id: the alias
// "me" or a profile GUID.
var profileIDPattern = regexp.MustCompile(`(?i)^(me|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// profileDataSourceSchema is the schema of the betterado_profile data source.
func profileDataSourceSchema() schema.Schema {
	return schema.Schema{

		Description: "Use this data source to look up an Azure DevOps user profile. Use `id = \"me\"` to fetch the authenticated user's own profile.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The profile identity to look up: a profile GUID, or `\"me\"` for the authenticated user. The value is kept exactly as configured; the resolved GUID is in `profile_id`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(profileIDPattern, "must be \"me\" or a profile GUID"),
				},
			},
			"details": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether to request the public profile details (core attributes). Defaults to `true`. When `false` the service returns only the display name, email address and public alias, and `core_attributes`, `country_name`, `contact_with_offers` and `avatar_url` stay empty.",
			},
			"core_attributes_filter": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Comma-delimited list of core attributes the service should return (`Email`, `Avatar`, `DisplayName`, `ContactWithOffers`). Defaults to `" + profileDefaultCoreAttributes + "`. `contact_with_offers` is only returned when `ContactWithOffers` is listed.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"force_refresh": schema.BoolAttribute{
				Optional:    true,
				Description: "Sent to the service as `forceRefresh`. The service documents the flag as not used in this version; it is accepted and has no effect on the result today.",
			},
			"partition": schema.StringAttribute{
				Optional:    true,
				Description: "Sent to the service as `partition`: the named group of attributes to return. The service accepts the parameter without changing the result for the core profile today.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"with_attributes": schema.BoolAttribute{
				Optional:    true,
				Description: "Sent to the service as `withAttributes`: whether to return the application attribute container. When unset the parameter is not sent.",
			},
			"profile_id": schema.StringAttribute{
				Computed:    true,
				Description: "The GUID of the profile the service resolved `id` to.",
			},
			"profile_state": schema.StringAttribute{
				Computed:    true,
				Description: "The state of the profile: `custom`, `customReadOnly` or `readOnly`. Null when the service does not return one (an identity-provider backed profile has none).",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum revision number of any attribute of the profile. Null when the service does not return one.",
			},
			"time_stamp": schema.StringAttribute{
				Computed:    true,
				Description: "The time the profile was last changed. Null when the service does not return one.",
			},
			"unconfirmed_email_address": schema.StringAttribute{
				Computed:    true,
				Description: "The e-mail address awaiting confirmation (the `UnconfirmedEmailAddress` core attribute). Null when `details` is `false` or the service has none.",
			},
			"terms_of_service_version": schema.Int64Attribute{
				Computed:    true,
				Description: "The version of the terms of service the profile owner accepted (the `TermsOfServiceVersion` core attribute). Null when `details` is `false` or the service has none.",
			},
			"terms_of_service_accept_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the profile owner accepted the terms of service (the `TermsOfServiceAcceptDate` core attribute). Null when `details` is `false` or the service has none.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the profile.",
			},
			"email_address": schema.StringAttribute{
				Computed:    true,
				Description: "The email address of the profile.",
			},
			"public_alias": schema.StringAttribute{
				Computed:    true,
				Description: "The public alias of the profile.",
			},
			"avatar_url": schema.StringAttribute{
				Computed:           true,
				DeprecationMessage: "Despite its name this holds the base64-encoded avatar image, not a URL. Use `avatar_base64`.",
				Description:        "Deprecated: the same value as `avatar_base64` (base64-encoded PNG image data, not a URL). Empty when the profile has no avatar.",
			},
			"avatar_base64": schema.StringAttribute{
				Computed:    true,
				Description: "The base64-encoded PNG avatar of the profile. Empty when the profile has no avatar or `details` is `false`.",
			},
			"avatar_size": schema.StringAttribute{
				Computed:    true,
				Description: "The size of the avatar image (`large`, `medium` or `small`). Null when the service does not return one.",
			},
			"avatar_is_auto_generated": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the avatar was generated by the service rather than uploaded by the profile owner. Null when the service does not return it.",
			},
			"avatar_time_stamp": schema.StringAttribute{
				Computed:    true,
				Description: "The time the avatar was last changed. Null when the service does not return one.",
			},
			"core_revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The maximum revision number of any core attribute of the profile.",
			},
			"country_name": schema.StringAttribute{
				Computed:    true,
				Description: "The country or region code of the profile (the `CountryName` core attribute). Null when the service does not return it.",
			},
			"contact_with_offers": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the profile owner agreed to be contacted with offers (the `ContactWithOffers` core attribute). Null unless `ContactWithOffers` is in `core_attributes_filter` and the service has a value.",
			},
			"core_attributes": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The core profile attributes, keyed by attribute name (for example `DisplayName`, `CountryName`, `Avatar`). Null when `details` is `false`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descriptor": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "Identifies the attribute by name and container.",
							Attributes: map[string]schema.Attribute{
								"attribute_name": schema.StringAttribute{
									Computed:    true,
									Description: "The name of the attribute.",
								},
								"container_name": schema.StringAttribute{
									Computed:    true,
									Description: "The container the attribute resides in.",
								},
							},
						},
						"revision": schema.Int64Attribute{
							Computed:    true,
							Description: "The revision number of the attribute. Null when the service does not return one.",
						},
						"time_stamp": schema.StringAttribute{
							Computed:    true,
							Description: "The time the attribute was last changed. Null when the service does not return one.",
						},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The value of the attribute. A string value is returned as is; a number, boolean or object value is returned as its JSON text.",
						},
					},
				},
			},
			"application_container": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The application attribute container of the profile (named key/value attributes). Null unless the service returns one.",
				Attributes: map[string]schema.Attribute{
					"container_name": schema.StringAttribute{
						Computed:    true,
						Description: "The name of the container.",
					},
					"revision": schema.Int64Attribute{
						Computed:    true,
						Description: "The maximum revision number of any attribute within the container.",
					},
					"attributes": schema.MapNestedAttribute{
						Computed:    true,
						Description: "The attributes stored by the container, keyed by attribute name.",
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"descriptor_attribute_name": schema.StringAttribute{
									Computed:    true,
									Description: "The name of the attribute, from its descriptor.",
								},
								"descriptor_container_name": schema.StringAttribute{
									Computed:    true,
									Description: "The container the attribute resides in, from its descriptor.",
								},
								"revision": schema.Int64Attribute{
									Computed:    true,
									Description: "The revision number of the attribute.",
								},
								"time_stamp": schema.StringAttribute{
									Computed:    true,
									Description: "The time the attribute was last changed.",
								},
								"value": schema.StringAttribute{
									Computed:    true,
									Description: "The value of the attribute. A string value is returned as is; any other value is returned as its JSON text.",
								},
							},
						},
					},
				},
			},
		},
	}
}
