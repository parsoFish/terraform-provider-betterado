package delegatedauthorization

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	sdk "github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*oauthAuthorizationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*oauthAuthorizationsDataSource)(nil)
)

var oauthAuthorizationsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewOAuthAuthorizationsDataSource is the constructor for the framework provider.
func NewOAuthAuthorizationsDataSource() datasource.DataSource {
	return &oauthAuthorizationsDataSource{}
}

// oauthAuthorizationsDataSource is the terraform-plugin-framework
// implementation of the betterado_oauth_authorizations data source: the
// delegated OAuth authorizations a user has granted to applications.
type oauthAuthorizationsDataSource struct {
	client *client.AggregatedClient
}

type oauthAuthorizationsModel struct {
	ID             types.String `tfsdk:"id"`
	UserID         types.String `tfsdk:"user_id"`
	Authorizations types.List   `tfsdk:"authorizations"`
}

// oauthAuthorizationsEntryTypes is the object type of one entry of authorizations.
var oauthAuthorizationsEntryTypes = map[string]attr.Type{
	"access_issued":    types.StringType,
	"audience":         types.StringType,
	"authorization_id": types.StringType,
	"identity_id":      types.StringType,
	"is_access_used":   types.BoolType,
	"is_valid":         types.BoolType,
	"redirect_uri":     types.StringType,
	"registration_id":  types.StringType,
	"scopes":           types.StringType,
	"source":           types.StringType,
	"valid_from":       types.StringType,
	"valid_to":         types.StringType,
}

func (d *oauthAuthorizationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_authorizations"
}

func (d *oauthAuthorizationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the delegated OAuth authorizations a user has granted to applications. " +
			"The list is empty for a user that has granted none. Revoking an authorization is not offered.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the user the authorizations were read for.",
			},
			"user_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID (UUID) of the user whose authorizations to list. Defaults to the signed-in user.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(oauthAuthorizationsUUIDPattern, "must be a UUID"),
				},
			},
			"authorizations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The authorizations of the user, ordered by authorization ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"access_issued":    schema.StringAttribute{Computed: true, Description: "When access was first issued, as an RFC 3339 timestamp."},
						"audience":         schema.StringAttribute{Computed: true, Description: "The audience the authorization was issued for."},
						"authorization_id": schema.StringAttribute{Computed: true, Description: "The ID of the authorization."},
						"identity_id":      schema.StringAttribute{Computed: true, Description: "The ID of the identity that granted the authorization."},
						"is_access_used":   schema.BoolAttribute{Computed: true, Description: "Whether the issued access has been used."},
						"is_valid":         schema.BoolAttribute{Computed: true, Description: "Whether the authorization is still valid."},
						"redirect_uri":     schema.StringAttribute{Computed: true, Description: "The redirect URI of the application the authorization was granted to."},
						"registration_id":  schema.StringAttribute{Computed: true, Description: "The ID of the OAuth application registration the authorization was granted to."},
						"scopes":           schema.StringAttribute{Computed: true, Description: "The space-delimited scopes the authorization grants."},
						"source":           schema.StringAttribute{Computed: true, Description: "The source of the authorization."},
						"valid_from":       schema.StringAttribute{Computed: true, Description: "When the authorization became valid, as an RFC 3339 timestamp."},
						"valid_to":         schema.StringAttribute{Computed: true, Description: "When the authorization expires, as an RFC 3339 timestamp."},
					},
				},
			},
		},
	}
}

func (d *oauthAuthorizationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *oauthAuthorizationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.OAuthAuthorizationsClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	var config oauthAuthorizationsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var userID uuid.UUID
	if config.UserID.IsNull() || config.UserID.IsUnknown() {
		current, err := d.client.OAuthAuthorizationsClient.CurrentUserID(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error reading the signed-in user", err.Error())
			return
		}
		userID = current
	} else {
		parsed, err := uuid.Parse(config.UserID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("user_id"), "Invalid user_id", err.Error())
			return
		}
		userID = parsed
	}

	found, err := d.client.OAuthAuthorizationsClient.ListAuthorizations(ctx, userID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OAuth authorizations", err.Error())
		return
	}

	list, diags := oauthAuthorizationsFlatten(ctx, found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := oauthAuthorizationsModel{
		ID:             types.StringValue(userID.String()),
		UserID:         types.StringValue(userID.String()),
		Authorizations: list,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// oauthAuthorizationsFlatten maps the authorizations of the API to the list
// attribute, ordered by authorization ID. A field the service leaves out is null.
func oauthAuthorizationsFlatten(ctx context.Context, found []sdk.Authorization) (types.List, diag.Diagnostics) {
	sorted := append([]sdk.Authorization(nil), found...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return oauthAuthorizationsUUIDText(sorted[i].AuthorizationId) < oauthAuthorizationsUUIDText(sorted[j].AuthorizationId)
	})

	objectType := types.ObjectType{AttrTypes: oauthAuthorizationsEntryTypes}
	elements := make([]attr.Value, 0, len(sorted))
	var diags diag.Diagnostics
	for _, a := range sorted {
		obj, d := types.ObjectValue(oauthAuthorizationsEntryTypes, map[string]attr.Value{
			"access_issued":    oauthAuthorizationsTime(a.AccessIssued),
			"audience":         types.StringPointerValue(a.Audience),
			"authorization_id": oauthAuthorizationsUUID(a.AuthorizationId),
			"identity_id":      oauthAuthorizationsUUID(a.IdentityId),
			"is_access_used":   types.BoolPointerValue(a.IsAccessUsed),
			"is_valid":         types.BoolPointerValue(a.IsValid),
			"redirect_uri":     types.StringPointerValue(a.RedirectUri),
			"registration_id":  oauthAuthorizationsUUID(a.RegistrationId),
			"scopes":           types.StringPointerValue(a.Scopes),
			"source":           types.StringPointerValue(a.Source),
			"valid_from":       oauthAuthorizationsTime(a.ValidFrom),
			"valid_to":         oauthAuthorizationsTime(a.ValidTo),
		})
		diags.Append(d...)
		elements = append(elements, obj)
	}
	list, d := types.ListValue(objectType, elements)
	diags.Append(d...)
	return list, diags
}

func oauthAuthorizationsUUIDText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func oauthAuthorizationsUUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func oauthAuthorizationsTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}
