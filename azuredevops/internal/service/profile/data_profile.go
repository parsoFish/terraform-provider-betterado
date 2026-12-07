package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &profileDataSource{}
	_ datasource.DataSourceWithConfigure = &profileDataSource{}
)

// profileDataSource implements the betterado_profile framework data source.
type profileDataSource struct {
	client *client.AggregatedClient
	// httpClient sends the profile request.
	httpClient *http.Client
	// baseURLOverride replaces the VSSPS base URL derived from the organisation
	// URL; it is set by unit tests only.
	baseURLOverride string
}

// NewProfileDataSource returns a new framework data source for betterado_profile.
func NewProfileDataSource() datasource.DataSource {
	return &profileDataSource{httpClient: newProfileHTTPClient()}
}

// profileDataModel is the tfsdk model for the betterado_profile data source.
type profileDataModel struct {
	ID                   types.String `tfsdk:"id"`
	Details              types.Bool   `tfsdk:"details"`
	CoreAttributesFilter types.String `tfsdk:"core_attributes_filter"`
	DisplayName          types.String `tfsdk:"display_name"`
	EmailAddress         types.String `tfsdk:"email_address"`
	PublicAlias          types.String `tfsdk:"public_alias"`
	AvatarURL            types.String `tfsdk:"avatar_url"`
	CoreRevision         types.Int64  `tfsdk:"core_revision"`
	CountryName          types.String `tfsdk:"country_name"`
	ContactWithOffers    types.Bool   `tfsdk:"contact_with_offers"`
	CoreAttributes       types.Map    `tfsdk:"core_attributes"`
	ApplicationContainer types.Object `tfsdk:"application_container"`
}

func (d *profileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_profile"
}

func (d *profileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to look up an Azure DevOps user profile. Use `id = \"me\"` to fetch the authenticated user's own profile.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The profile identity to look up: a profile GUID, or `\"me\"` for the authenticated user. The value is kept exactly as configured.",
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
				Computed:    true,
				Optional:    true,
				Description: "Base64-encoded PNG avatar of the profile. May be empty if the user has no custom avatar.",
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

func (d *profileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *profileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_profile data source Read: provider client not configured")
		return
	}

	var model profileDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := model.ID.ValueString()
	if id == "" {
		resp.Diagnostics.AddError("Invalid id", "id must be a non-empty string (use \"me\" for the authenticated user)")
		return
	}

	opts := profileRequestOptions{Details: true, CoreAttributes: profileDefaultCoreAttributes}
	if !model.Details.IsNull() && !model.Details.IsUnknown() {
		opts.Details = model.Details.ValueBool()
	}
	if !model.CoreAttributesFilter.IsNull() && !model.CoreAttributesFilter.IsUnknown() {
		opts.CoreAttributes = model.CoreAttributesFilter.ValueString()
	}

	// Call the VSSPS profile endpoint directly, bypassing the SDK's
	// location-service discovery (OPTIONS /_apis) which can return 401 when
	// the PAT is scoped to a single org. Org-scoped PATs only work against the
	// organisation's own VSSPS host.
	baseURL := d.baseURLOverride
	if baseURL == "" {
		derived, err := profileVsspsBaseURL(d.client.OrganizationURL)
		if err != nil {
			resp.Diagnostics.AddError("Cannot derive the profile service URL", err.Error())
			return
		}
		baseURL = derived
	}
	httpClient := d.httpClient
	if httpClient == nil {
		httpClient = newProfileHTTPClient()
	}

	p, err := fetchProfile(ctx, httpClient, profileRequestURL(baseURL, id, opts), d.client.BasicAuth)
	if err != nil {
		if isProfileNotFound(err) {
			resp.Diagnostics.AddError("Profile not found", fmt.Sprintf("no profile %q exists in this organization: %s", id, err))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading profile %q: %s", id, err))
		return
	}
	if p == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading profile %q: the service returned no profile", id))
		return
	}

	// id stays as configured (it is a Required input); the request options are
	// recorded as sent.
	model.Details = types.BoolValue(opts.Details)
	model.CoreAttributesFilter = types.StringValue(opts.CoreAttributes)
	resp.Diagnostics.Append(profileApplyProfile(&model, p)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// extractStringAttr converts an interface{} value from a core profile attribute
// to a string.
func extractStringAttr(v interface{}) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case map[string]interface{}:
		if s, ok := val["value"].(string); ok {
			return s
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		return s
	}
	return string(b)
}
