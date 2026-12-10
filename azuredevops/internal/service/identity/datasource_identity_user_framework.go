package identity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &identityUserDataSource{}

// identityUserDataSource is the terraform-plugin-framework data source for
// betterado_identity_user.
type identityUserDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityUserDataSource returns a new framework data source for betterado_identity_user.
func NewIdentityUserDataSource() datasource.DataSource {
	return &identityUserDataSource{}
}

// identityUserDataSourceModel is the tfsdk model for the data source.
type identityUserDataSourceModel struct {
	ID                          types.String `tfsdk:"id"`
	Name                        types.String `tfsdk:"name"`
	SearchFilter                types.String `tfsdk:"search_filter"`
	QueryMembership             types.String `tfsdk:"query_membership"`
	PropertiesFilter            types.String `tfsdk:"properties_filter"`
	IncludeRestrictedVisibility types.Bool   `tfsdk:"include_restricted_visibility"`
	Options                     types.String `tfsdk:"options"`
	Descriptor                  types.String `tfsdk:"descriptor"`
	SubjectDescriptor           types.String `tfsdk:"subject_descriptor"`
	ProviderDisplayName         types.String `tfsdk:"provider_display_name"`
	CustomDisplayName           types.String `tfsdk:"custom_display_name"`
	IsActive                    types.Bool   `tfsdk:"is_active"`
	IsContainer                 types.Bool   `tfsdk:"is_container"`
	MasterID                    types.String `tfsdk:"master_id"`
	MemberIDs                   types.List   `tfsdk:"member_ids"`
	MemberOf                    types.List   `tfsdk:"member_of"`
	Members                     types.List   `tfsdk:"members"`
	MetaTypeID                  types.Int64  `tfsdk:"meta_type_id"`
	Properties                  types.Map    `tfsdk:"properties"`
	ResourceVersion             types.Int64  `tfsdk:"resource_version"`
	SocialDescriptor            types.String `tfsdk:"social_descriptor"`
	UniqueUserID                types.Int64  `tfsdk:"unique_user_id"`
}

func (d *identityUserDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_user"
}

func identityUserQueryMembershipValues() []string {
	v := identity.QueryMembershipValues
	return []string{string(v.None), string(v.Direct), string(v.Expanded), string(v.ExpandedUp), string(v.ExpandedDown)}
}

func identityUserOptionsValues() []string {
	v := identity.ReadIdentitiesOptionsValues
	return []string{string(v.None), string(v.FilterIllegalMemberships)}
}

func (d *identityUserDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	computedList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps identity (a user, or a group with search_filter LocalGroupName or General) by exact name with an optional search filter.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The identity ID of the user."),
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name to search for the identity user. It must equal, case-insensitively, a name the identity is known by under search_filter.",
				Validators:  []validator.String{stringvalidator.RegexMatches(identityUserNonBlank, "must not be empty or blank")},
			},
			"search_filter": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The search filter to use. One of: AccountName, DisplayName, MailAddress, General, LocalGroupName. " +
					"LocalGroupName searches Azure DevOps groups only. Defaults to General.",
				Validators: []validator.String{stringvalidator.OneOf(identityUserSearchFilters...)},
			},
			"query_membership": schema.StringAttribute{
				Optional: true,
				Description: "The membership information to return with the identity. One of: none, direct, expanded, expandedUp, expandedDown. " +
					"member_ids, member_of and members are populated only when this is set to a value other than none.",
				Validators: []validator.String{stringvalidator.OneOf(identityUserQueryMembershipValues()...)},
			},
			"properties_filter": schema.StringAttribute{
				Optional:    true,
				Description: "A comma separated list of identity property names to request, or * for all. The service returns its default property bag when this is unset.",
				Validators:  []validator.String{stringvalidator.RegexMatches(identityUserNonBlank, "must not be empty or blank")},
			},
			"include_restricted_visibility": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether identities with restricted visibility are included in the search.",
			},
			"options": schema.StringAttribute{
				Optional:    true,
				Description: "Read options. One of: none, filterIllegalMemberships.",
				Validators:  []validator.String{stringvalidator.OneOf(identityUserOptionsValues()...)},
			},
			"descriptor":            computedString("The descriptor of the identity user."),
			"subject_descriptor":    computedString("The subject descriptor of the identity user."),
			"provider_display_name": computedString("The display name of the identity as specified by the source identity provider."),
			"custom_display_name":   computedString("The custom display name of the identity, if any. Built-in service accounts carry their readable name here."),
			"is_active":             schema.BoolAttribute{Computed: true, Description: "True if the identity has a membership in any Azure DevOps group in the organization."},
			"is_container":          schema.BoolAttribute{Computed: true, Description: "True if the identity is a group."},
			"master_id":             computedString("The master identity ID."),
			"member_ids":            computedList("The IDs of the members of the identity (groups only). Populated only when query_membership is set."),
			"member_of":             computedList("The descriptors of the groups the identity is a member of. Populated only when query_membership is set."),
			"members":               computedList("The descriptors of the members of the identity. Populated only when query_membership is set."),
			"meta_type_id":          schema.Int64Attribute{Computed: true, Description: "The identity meta type."},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The identity property bag (for example Account, Domain, Mail, Description), as name to value.",
			},
			"resource_version":  schema.Int64Attribute{Computed: true, Description: "The server revision counter of the identity record."},
			"social_descriptor": computedString("The social descriptor of the identity (Microsoft accounts)."),
			"unique_user_id":    schema.Int64Attribute{Computed: true, Description: "The server-assigned numeric user ID."},
		},
	}
}

func (d *identityUserDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// identityUserLookupFromModel turns the optional inputs into ReadIdentities options.
func identityUserLookupFromModel(model identityUserDataSourceModel) identityUserLookupOptions {
	var opts identityUserLookupOptions
	if !model.QueryMembership.IsNull() && !model.QueryMembership.IsUnknown() {
		q := identity.QueryMembership(model.QueryMembership.ValueString())
		opts.QueryMembership = &q
	}
	if !model.PropertiesFilter.IsNull() && !model.PropertiesFilter.IsUnknown() {
		p := model.PropertiesFilter.ValueString()
		opts.Properties = &p
	}
	if !model.IncludeRestrictedVisibility.IsNull() && !model.IncludeRestrictedVisibility.IsUnknown() {
		b := model.IncludeRestrictedVisibility.ValueBool()
		opts.IncludeRestrictedVisibility = &b
	}
	if !model.Options.IsNull() && !model.Options.IsUnknown() {
		o := identity.ReadIdentitiesOptions(model.Options.ValueString())
		opts.Options = &o
	}
	return opts
}

func (d *identityUserDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_user data source Read: provider client not configured")
		return
	}

	var model identityUserDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	userName := model.Name.ValueString()
	searchFilter := model.SearchFilter.ValueString()
	if searchFilter == "" {
		searchFilter = identityUserFilterGeneral
	}

	// Query ADO for list of identity users with filter.
	filterUser, err := getIdentityUsersWithFilterValue(ctx, d.client, searchFilter, userName, identityUserLookupFromModel(model))
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Finding user with filter %s. Error: %v", searchFilter, err))
		return
	}

	// Select the exact match in the results.
	targetUser, err := selectIdentityUser(filterUser, userName, searchFilter)
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Selecting user with name: %s, with filter: %s. Error: %v", userName, searchFilter, err))
		return
	}
	if targetUser == nil {
		resp.Diagnostics.AddError("Not found",
			fmt.Sprintf("Could not find user with name: %s, with filter: %s", userName, searchFilter))
		return
	}
	if targetUser.Id == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("The identity found for name: %s, with filter: %s has no id", userName, searchFilter))
		return
	}

	model.SearchFilter = types.StringValue(searchFilter)
	resp.Diagnostics.Append(flattenIdentityUser(ctx, &model, targetUser)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
