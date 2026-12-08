package identity

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var _ datasource.DataSource = &identityGroupsDataSource{}

// identityGroupsDataSource is the terraform-plugin-framework data source for
// betterado_identity_groups.
type identityGroupsDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityGroupsDataSource returns a new framework data source for betterado_identity_groups.
func NewIdentityGroupsDataSource() datasource.DataSource {
	return &identityGroupsDataSource{}
}

// identityGroupsReadChunkSize is how many group ids go into one ReadIdentities
// call. Each id adds 37 characters to the query string, so a project or
// organisation with hundreds of groups would otherwise exceed URL limits.
const identityGroupsReadChunkSize = 50

// identityGroupsIDPrefix prefixes the data source id.
const identityGroupsIDPrefix = "identity-groups"

// identityGroupsUUIDPattern matches the canonical textual form of a UUID.
var identityGroupsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identityGroupsQueryMembershipValues are the membership modes of the identity
// service, spelled as the REST API documents them. The service reads them
// case-insensitively.
var identityGroupsQueryMembershipValues = []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"}

// identityGroupsDataSourceModel is the tfsdk model for the data source.
type identityGroupsDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	QueryMembership types.String `tfsdk:"query_membership"`
	IncludeDeleted  types.Bool   `tfsdk:"include_deleted"`
	Recurse         types.Bool   `tfsdk:"recurse"`
	Properties      types.List   `tfsdk:"properties"`
	Groups          types.Set    `tfsdk:"groups"`
}

func (d *identityGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_groups"
}

func (d *identityGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	computedBool := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	computedInt := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, Description: desc}
	}
	computedStringList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
	}

	resp.Schema = schema.Schema{
		Description: "Looks up Azure DevOps identity groups with an optional project scope.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The identifier of this data source: derived from project_id, so it is stable across reads.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project to scope the group lookup.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"query_membership": schema.StringAttribute{
				Optional: true,
				Description: "How much membership information to return for each group: " +
					strings.Join(identityGroupsQueryMembershipValues, ", ") +
					". member_ids, member_of and members are populated only when this is set to something other than None.",
				Validators: []validator.String{stringvalidator.OneOf(identityGroupsQueryMembershipValues...)},
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "The deleted flag of the group listing. When true the service lists the deleted groups of the scope (and only those); when false or unset it lists the live groups.",
			},
			"recurse": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether the group listing recurses into nested scopes. The service default applies when unset.",
			},
			"properties": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of the property-bag entries to return for each group, or [\"*\"] for all of them. The service default applies when unset.",
				Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"groups": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The set of identity groups.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  computedString("The UUID of the identity group."),
						"name":                computedString("The display name of the group."),
						"descriptor":          computedString("The descriptor of the identity group."),
						"subject_descriptor":  computedString("The subject descriptor of the identity group."),
						"is_active":           computedBool("True if the identity has a membership in any Azure DevOps group in the organization."),
						"is_container":        computedBool("True if the identity is a group."),
						"custom_display_name": computedString("The custom display name override of the identity, if any."),
						"master_id":           computedString("The master identity id (the group listing's masterId)."),
						"member_ids":          computedStringList("Ids of the members of the group. Populated only when query_membership is set."),
						"member_of":           computedStringList("Descriptors of the groups this group is a member of. Populated only when query_membership is set."),
						"members":             computedStringList("Descriptors of the members of the group. Populated only when query_membership is set."),
						"meta_type_id":        computedInt("The identity meta type enum."),
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The property bag of the identity (Description, Account, Domain, ScopeId, ...), each value rendered as a string.",
						},
						"resource_version":  computedInt("The server revision counter of the identity record."),
						"social_descriptor": computedString("The social descriptor of the identity."),
						"unique_user_id":    computedInt("The server-assigned numeric user id."),
					},
				},
			},
		},
	}
}

func (d *identityGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// identityGroupsListArgs builds the ListGroups arguments from the configuration.
func identityGroupsListArgs(model identityGroupsDataSourceModel, properties *string) identity.ListGroupsArgs {
	projectID := model.ProjectID.ValueString()
	args := identity.ListGroupsArgs{ScopeIds: &projectID, Properties: properties}
	if !model.IncludeDeleted.IsNull() && !model.IncludeDeleted.IsUnknown() {
		args.Deleted = model.IncludeDeleted.ValueBoolPointer()
	}
	if !model.Recurse.IsNull() && !model.Recurse.IsUnknown() {
		args.Recurse = model.Recurse.ValueBoolPointer()
	}
	return args
}

// identityGroupsIDs lists the ids of the groups, skipping a group the service
// returned without one.
func identityGroupsIDs(groups []identity.Identity) []string {
	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		if group.Id == nil {
			continue
		}
		ids = append(ids, group.Id.String())
	}
	return ids
}

// identityGroupsReadAll resolves the groups in chunks so no request carries an
// unbounded id list.
func identityGroupsReadAll(ctx context.Context, c *client.AggregatedClient, ids []string, base identity.ReadIdentitiesArgs) ([]identity.Identity, error) {
	resolved := make([]identity.Identity, 0, len(ids))
	for start := 0; start < len(ids); start += identityGroupsReadChunkSize {
		end := min(start+identityGroupsReadChunkSize, len(ids))
		chunk := strings.Join(ids[start:end], ",")
		args := base
		args.IdentityIds = &chunk
		identities, err := c.IdentityClient.ReadIdentities(ctx, args)
		if err != nil {
			return nil, err
		}
		if identities != nil {
			resolved = append(resolved, *identities...)
		}
	}
	return resolved, nil
}

func (d *identityGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_groups data source Read: provider client not configured")
		return
	}

	var model identityGroupsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()

	var propertyNames []string
	if !model.Properties.IsNull() && !model.Properties.IsUnknown() {
		resp.Diagnostics.Append(model.Properties.ElementsAs(ctx, &propertyNames, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	properties := identityGroupsJoinProperties(propertyNames)

	// Get groups in the specified project.
	listed, err := d.client.IdentityClient.ListGroups(d.client.Ctx, identityGroupsListArgs(model, properties))
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Failed to get groups for project with ID %s. Error: %v", projectID, err))
		return
	}
	var groups []identity.Identity
	if listed != nil {
		groups = *listed
	}

	readArgs := identity.ReadIdentitiesArgs{Properties: properties}
	if !model.QueryMembership.IsNull() && !model.QueryMembership.IsUnknown() {
		membership := identity.QueryMembership(model.QueryMembership.ValueString())
		readArgs.QueryMembership = &membership
	}
	identityGroups, err := identityGroupsReadAll(d.client.Ctx, d.client, identityGroupsIDs(groups), readArgs)
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Failed to get Identity Groups for project with ID %s. Error: %v", projectID, err))
		return
	}

	groupItems := make([]identityGroupItemModel, 0, len(identityGroups))
	listedByID := make(map[uuid.UUID]identity.Identity, len(groups))
	for _, group := range groups {
		if group.Id != nil {
			listedByID[*group.Id] = group
		}
	}
	for _, grp := range identityGroups {
		if grp.Id != nil {
			if listedGroup, found := listedByID[*grp.Id]; found {
				grp = identityGroupsFillFromListing(grp, listedGroup)
			}
		}
		item, diags := identityGroupsItemFlatten(ctx, grp)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		groupItems = append(groupItems, item)
	}

	groupsSet, diags := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: identityGroupItemAttrTypes}, groupItems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(identityGroupsID(projectID))
	model.Groups = groupsSet

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// identityGroupsID derives the data source id from the scope it reads, so it
// is the same on every read.
func identityGroupsID(projectID string) string {
	if projectID == "" {
		return identityGroupsIDPrefix
	}
	return identityGroupsIDPrefix + "-" + projectID
}
