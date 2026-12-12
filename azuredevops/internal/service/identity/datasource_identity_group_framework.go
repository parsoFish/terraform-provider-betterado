package identity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var _ datasource.DataSource = &identityGroupDataSource{}

// identityGroupDataSource is the terraform-plugin-framework data source for
// betterado_identity_group.
type identityGroupDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityGroupDataSource returns a new framework data source for betterado_identity_group.
func NewIdentityGroupDataSource() datasource.DataSource {
	return &identityGroupDataSource{}
}

// identityGroupDataSourceModel is the tfsdk model for the data source.
type identityGroupDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	ProjectID         types.String `tfsdk:"project_id"`
	Descriptor        types.String `tfsdk:"descriptor"`
	SubjectDescriptor types.String `tfsdk:"subject_descriptor"`

	QueryMembership types.String `tfsdk:"query_membership"`
	IncludeDeleted  types.Bool   `tfsdk:"include_deleted"`
	Recurse         types.Bool   `tfsdk:"recurse"`
	PropertyNames   types.List   `tfsdk:"property_names"`

	ProviderDisplayName types.String `tfsdk:"provider_display_name"`
	CustomDisplayName   types.String `tfsdk:"custom_display_name"`
	IsActive            types.Bool   `tfsdk:"is_active"`
	IsContainer         types.Bool   `tfsdk:"is_container"`
	MasterID            types.String `tfsdk:"master_id"`
	MemberIDs           types.List   `tfsdk:"member_ids"`
	MemberOf            types.List   `tfsdk:"member_of"`
	Members             types.List   `tfsdk:"members"`
	MetaTypeID          types.Int64  `tfsdk:"meta_type_id"`
	Properties          types.Map    `tfsdk:"properties"`
	ResourceVersion     types.Int64  `tfsdk:"resource_version"`
	SocialDescriptor    types.String `tfsdk:"social_descriptor"`
	UniqueUserID        types.Int64  `tfsdk:"unique_user_id"`
}

func (d *identityGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_group"
}

func (d *identityGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps identity group by name within a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The identity ID of the group.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The provider display name of the group (e.g. [ProjectName]\\GroupName). Matched case-insensitively; the canonical spelling is returned in `provider_display_name`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(identityGroupNonBlank, "must not be empty or blank"),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (UUID) of the project the group belongs to.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the identity group.",
			},
			"subject_descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The subject descriptor of the identity group.",
			},
			"query_membership": schema.StringAttribute{
				Optional:    true,
				Description: "Which membership data to read into `members`, `member_of` and `member_ids`: `none` (default), `direct`, `expanded`, `expandedUp` or `expandedDown`.",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(identityGroupQueryMembershipValues...),
				},
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Also look for the group among the deleted groups of the project when no live group has that name.",
			},
			"recurse": schema.BoolAttribute{
				Optional:    true,
				Description: "Also list the groups of child scopes of the project (the `recurse` parameter of the group listing).",
			},
			"property_names": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of the identity properties to request (`*` for all). Selects which entries are returned in `properties`.",
				Validators: []validator.List{
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(identityGroupNonBlank, "must not be empty or blank")),
				},
			},
			"provider_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The canonical display name of the group as given by the source identity provider.",
			},
			"custom_display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The custom display name override of the group, when one is set.",
			},
			"is_active": schema.BoolAttribute{
				Computed:    true,
				Description: "True when the identity has a membership in any Azure DevOps group in the organization.",
			},
			"is_container": schema.BoolAttribute{
				Computed:    true,
				Description: "True when the identity is a group.",
			},
			"master_id": schema.StringAttribute{
				Computed:    true,
				Description: "The master identity ID of the group.",
			},
			"member_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "IDs of the members of the group. Populated only when `query_membership` is set to something other than `none`.",
			},
			"member_of": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Descriptors of the groups this group is a member of. Populated only when `query_membership` is set to something other than `none`.",
			},
			"members": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Descriptors of the members of the group. Populated only when `query_membership` is set to something other than `none`.",
			},
			"meta_type_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The identity meta type enum value.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The property bag of the group (for example `Description`, `Account`, `Domain`, `ScopeType`), as name to value.",
			},
			"resource_version": schema.Int64Attribute{
				Computed:    true,
				Description: "The server revision counter of the identity record.",
			},
			"social_descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The social descriptor of the identity group.",
			},
			"unique_user_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The server-assigned numeric id of the identity.",
			},
		},
	}
}

func (d *identityGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_group data source Read: provider client not configured")
		return
	}

	var model identityGroupDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	groupName := model.Name.ValueString()
	projectID := model.ProjectID.ValueString()

	var propertyNames []string
	if !model.PropertyNames.IsNull() && !model.PropertyNames.IsUnknown() {
		resp.Diagnostics.Append(model.PropertyNames.ElementsAs(ctx, &propertyNames, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	propertyFilter := identityGroupPropertyFilter(propertyNames)

	// Get groups in the specified project and select the group by name. The
	// service answers deleted=true with the deleted groups only, so
	// include_deleted searches the live groups first and the deleted ones next.
	listArgs := identityGroupListArgs{
		Recurse:    identityGroupBoolPtr(model.Recurse),
		Properties: propertyFilter,
	}
	targetGroup, err := identityGroupFind(ctx, d.client, projectID, groupName, listArgs)
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Failed to get groups for project with ID: %s. Error: %v", projectID, err))
		return
	}
	if targetGroup == nil && model.IncludeDeleted.ValueBool() {
		deleted := true
		listArgs.Deleted = &deleted
		targetGroup, err = identityGroupFind(ctx, d.client, projectID, groupName, listArgs)
		if err != nil {
			resp.Diagnostics.AddError("Read error",
				fmt.Sprintf("Failed to get deleted groups for project with ID: %s. Error: %v", projectID, err))
			return
		}
	}
	if targetGroup == nil {
		resp.Diagnostics.AddError("Not found",
			fmt.Sprintf("Cannot find group with name %s in project with ID %s", groupName, projectID))
		return
	}
	if targetGroup.Id == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("The service returned the group %s in project with ID %s without an identity ID", groupName, projectID))
		return
	}
	groupID := targetGroup.Id.String()

	readArgs := identity.ReadIdentityArgs{
		IdentityId: converter.String(groupID),
		Properties: propertyFilter,
	}
	if !model.QueryMembership.IsNull() && !model.QueryMembership.IsUnknown() {
		membership := identity.QueryMembership(model.QueryMembership.ValueString())
		readArgs.QueryMembership = &membership
	}
	identityGroup, err := d.client.IdentityClient.ReadIdentity(ctx, readArgs)
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Failed to get Identity for group with ID: %s. Error: %v", groupID, err))
		return
	}
	if identityGroup == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("The service returned no identity for group with ID: %s", groupID))
		return
	}

	resp.Diagnostics.Append(identityGroupFlatten(ctx, &model, identityGroup)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The listing is authoritative for the group's id and descriptor, and
	// carries the master id the single-identity read leaves out.
	if identityGroup.MasterId == nil {
		model.MasterID = identityGroupUUID(targetGroup.MasterId)
	}
	model.ID = types.StringValue(groupID)
	model.Descriptor = types.StringValue("")
	if targetGroup.Descriptor != nil {
		model.Descriptor = types.StringValue(*targetGroup.Descriptor)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// identityGroupBoolPtr returns the configured value, or nil when it is null or unknown.
func identityGroupBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}
