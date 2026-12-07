package personalaccesstokens

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tokenadmin"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	// personalAccessTokensMinPageSize and personalAccessTokensMaxPageSize are the
	// bounds the service enforces on pageSize (it answers 400 outside them).
	personalAccessTokensMinPageSize = 1
	personalAccessTokensMaxPageSize = 1000
	// personalAccessTokensMaxPages stops a service that keeps handing out
	// continuation tokens from looping the read forever.
	personalAccessTokensMaxPages = 1000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PersonalAccessTokensDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PersonalAccessTokensDataSource)(nil)
)

// NewPersonalAccessTokensDataSource is the constructor for the framework provider.
func NewPersonalAccessTokensDataSource() datasource.DataSource {
	return &PersonalAccessTokensDataSource{}
}

// PersonalAccessTokensDataSource is the terraform-plugin-framework
// implementation of the betterado_personal_access_tokens data source: the
// metadata of the personal access tokens (or SSH keys) of one user. It never
// carries a token value; the service does not return one for a list.
type PersonalAccessTokensDataSource struct {
	client *client.AggregatedClient
}

type personalAccessTokensDataModel struct {
	ID                types.String               `tfsdk:"id"`
	SubjectDescriptor types.String               `tfsdk:"subject_descriptor"`
	IsPublicFilter    types.Bool                 `tfsdk:"is_public_filter"`
	PageSize          types.Int64                `tfsdk:"page_size"`
	Tokens            []personalAccessTokenEntry `tfsdk:"tokens"`
}

type personalAccessTokenEntry struct {
	AccessID            types.String            `tfsdk:"access_id"`
	AuthorizationID     types.String            `tfsdk:"authorization_id"`
	DisplayName         types.String            `tfsdk:"display_name"`
	Scope               types.String            `tfsdk:"scope"`
	Source              types.String            `tfsdk:"source"`
	TargetAccounts      []types.String          `tfsdk:"target_accounts"`
	ValidFrom           types.String            `tfsdk:"valid_from"`
	ValidTo             types.String            `tfsdk:"valid_to"`
	IsValid             types.Bool              `tfsdk:"is_valid"`
	IsPublic            types.Bool              `tfsdk:"is_public"`
	UserID              types.String            `tfsdk:"user_id"`
	ClientID            types.String            `tfsdk:"client_id"`
	HostAuthorizationID types.String            `tfsdk:"host_authorization_id"`
	Claims              map[string]types.String `tfsdk:"claims"`
	PublicData          types.String            `tfsdk:"public_data"`
}

func (d *PersonalAccessTokensDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_personal_access_tokens"
}

func (d *PersonalAccessTokensDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the metadata of the personal access tokens (or SSH keys) of a user: " +
			"name, scope, validity and expiry. It never returns a token value. Reading another user's tokens needs a credential with the token administration permission.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the user the tokens were listed for.",
			},
			"subject_descriptor": schema.StringAttribute{
				Required:    true,
				Description: "The descriptor of the user whose tokens are listed, for example from the `betterado_user` data source.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"is_public_filter": schema.BoolAttribute{
				Optional:    true,
				Description: "`false` lists personal access tokens only, `true` lists SSH keys only. When unset the service applies its own default, personal access tokens.",
			},
			"page_size": schema.Int64Attribute{
				Optional: true,
				Description: "The number of tokens requested per page, from 1 to 1000. The data source follows the continuation token until " +
					"every token is read, so this only sets how many requests it takes.",
				Validators: []validator.Int64{int64validator.Between(personalAccessTokensMinPageSize, personalAccessTokensMaxPageSize)},
			},
			"tokens": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tokens, ordered by `authorization_id`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"access_id":             schema.StringAttribute{Computed: true, Description: "The access ID of the token."},
						"authorization_id":      schema.StringAttribute{Computed: true, Description: "The authorization ID of the token, the handle used to revoke it."},
						"display_name":          schema.StringAttribute{Computed: true, Description: "The name of the token."},
						"scope":                 schema.StringAttribute{Computed: true, Description: "The space-delimited list of scopes the token carries."},
						"source":                schema.StringAttribute{Computed: true, Description: "How the token was created, when the service reports it."},
						"target_accounts":       schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The IDs of the organizations the token is valid for."},
						"valid_from":            schema.StringAttribute{Computed: true, Description: "When the token becomes valid, as an RFC 3339 timestamp."},
						"valid_to":              schema.StringAttribute{Computed: true, Description: "When the token expires, as an RFC 3339 timestamp."},
						"is_valid":              schema.BoolAttribute{Computed: true, Description: "Whether the token is currently valid."},
						"is_public":             schema.BoolAttribute{Computed: true, Description: "`true` for an SSH key, `false` for a personal access token."},
						"user_id":               schema.StringAttribute{Computed: true, Description: "The ID of the user that owns the token."},
						"client_id":             schema.StringAttribute{Computed: true, Description: "The OAuth client ID of the token."},
						"host_authorization_id": schema.StringAttribute{Computed: true, Description: "The host authorization ID of the token."},
						"claims":                schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The claims of the token."},
						"public_data":           schema.StringAttribute{Computed: true, Description: "The public key data of an SSH key; null for a personal access token."},
					},
				},
			},
		},
	}
}

func (d *PersonalAccessTokensDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *PersonalAccessTokensDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.TokenAdminClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	var config personalAccessTokensDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := tokenadmin.ListPersonalAccessTokensArgs{SubjectDescriptor: config.SubjectDescriptor.ValueStringPointer()}
	if !config.IsPublicFilter.IsNull() && !config.IsPublicFilter.IsUnknown() {
		args.IsPublic = config.IsPublicFilter.ValueBoolPointer()
	}
	if !config.PageSize.IsNull() && !config.PageSize.IsUnknown() {
		size := int(config.PageSize.ValueInt64())
		args.PageSize = &size
	}

	found, err := personalAccessTokensListAll(ctx, d.client.TokenAdminClient, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading personal access tokens", err.Error())
		return
	}

	tokens := make([]personalAccessTokenEntry, 0, len(found))
	for i := range found {
		tokens = append(tokens, personalAccessTokenFlatten(&found[i]))
	}
	sort.SliceStable(tokens, func(i, j int) bool {
		return tokens[i].AuthorizationID.ValueString() < tokens[j].AuthorizationID.ValueString()
	})

	config.ID = config.SubjectDescriptor
	config.Tokens = tokens
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// personalAccessTokensListAll reads every page of the listing, following the
// continuation token until the service stops sending one. A token that does
// not advance, or more pages than personalAccessTokensMaxPages, is an error.
func personalAccessTokensListAll(ctx context.Context, c tokenadmin.Client, args tokenadmin.ListPersonalAccessTokensArgs) ([]delegatedauthorization.SessionToken, error) {
	var all []delegatedauthorization.SessionToken
	var continuation *string
	for page := 0; page < personalAccessTokensMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		args.ContinuationToken = continuation
		res, err := c.ListPersonalAccessTokens(ctx, args)
		if err != nil {
			return nil, err
		}
		if res == nil {
			return nil, fmt.Errorf("the service returned no page of tokens")
		}
		if res.Value != nil {
			all = append(all, *res.Value...)
		}
		if res.ContinuationToken == nil || *res.ContinuationToken == uuid.Nil {
			return all, nil
		}
		next := res.ContinuationToken.String()
		if continuation != nil && *continuation == next {
			return nil, fmt.Errorf("the continuation token %s did not advance; stopped after %d pages", next, page+1)
		}
		continuation = &next
	}
	return nil, fmt.Errorf("more than %d pages of tokens; stopped", personalAccessTokensMaxPages)
}

func personalAccessTokenFlatten(t *delegatedauthorization.SessionToken) personalAccessTokenEntry {
	entry := personalAccessTokenEntry{
		AccessID:            personalAccessTokenUUID(t.AccessId),
		AuthorizationID:     personalAccessTokenUUID(t.AuthorizationId),
		DisplayName:         types.StringPointerValue(t.DisplayName),
		Scope:               types.StringPointerValue(t.Scope),
		Source:              types.StringPointerValue(t.Source),
		ValidFrom:           personalAccessTokenTime(t.ValidFrom),
		ValidTo:             personalAccessTokenTime(t.ValidTo),
		IsValid:             types.BoolPointerValue(t.IsValid),
		IsPublic:            types.BoolPointerValue(t.IsPublic),
		UserID:              personalAccessTokenUUID(t.UserId),
		ClientID:            personalAccessTokenUUID(t.ClientId),
		HostAuthorizationID: personalAccessTokenUUID(t.HostAuthorizationId),
		PublicData:          types.StringPointerValue(t.PublicData),
		TargetAccounts:      []types.String{},
		Claims:              map[string]types.String{},
	}
	if t.TargetAccounts != nil {
		for i := range *t.TargetAccounts {
			entry.TargetAccounts = append(entry.TargetAccounts, types.StringValue((*t.TargetAccounts)[i].String()))
		}
	}
	if t.Claims != nil {
		for k, v := range *t.Claims {
			entry.Claims[k] = types.StringValue(v)
		}
	}
	return entry
}

func personalAccessTokenUUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func personalAccessTokenTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}
