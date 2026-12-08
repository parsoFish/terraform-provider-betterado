package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var _ datasource.DataSource = &feedPermissionsDataSource{}

// feedPermissionsDataSource is data.betterado_feed_permissions: the permissions
// set on one feed.
type feedPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedPermissionsDataSource returns the framework data source for
// data.betterado_feed_permissions.
func NewFeedPermissionsDataSource() datasource.DataSource {
	return &feedPermissionsDataSource{}
}

type feedPermissionsDataSourceModel struct {
	ID                          types.String `tfsdk:"id"`
	FeedID                      types.String `tfsdk:"feed_id"`
	ProjectID                   types.String `tfsdk:"project_id"`
	IncludeIDs                  types.Bool   `tfsdk:"include_ids"`
	ExcludeInheritedPermissions types.Bool   `tfsdk:"exclude_inherited_permissions"`
	IdentityDescriptor          types.String `tfsdk:"identity_descriptor"`
	IncludeDeletedFeeds         types.Bool   `tfsdk:"include_deleted_feeds"`
	Permissions                 types.List   `tfsdk:"permissions"`
}

type feedPermissionsEntryModel struct {
	IdentityDescriptor types.String `tfsdk:"identity_descriptor"`
	IdentityID         types.String `tfsdk:"identity_id"`
	DisplayName        types.String `tfsdk:"display_name"`
	Role               types.String `tfsdk:"role"`
	IsInheritedRole    types.Bool   `tfsdk:"is_inherited_role"`
}

func (d *feedPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_permissions"
}

func (d *feedPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the permissions set on an Azure DevOps Artifacts feed: who holds which role, and whether the role is inherited or set on the feed itself.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The project id (for a project feed) and the feed joined with \"/\"."},
			"feed_id": schema.StringAttribute{
				Required: true, Description: "The name or ID of the feed.",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"project_id": schema.StringAttribute{
				Optional: true, Description: "The ID of the project the feed belongs to. Omit for an organisation-scoped feed.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
			},
			"include_ids": schema.BoolAttribute{
				Optional: true, Description: "Return the identity id of every permission. The service leaves it out otherwise.",
			},
			"exclude_inherited_permissions": schema.BoolAttribute{
				Optional: true, Description: "Return only the permissions set explicitly on the feed.",
			},
			"identity_descriptor": schema.StringAttribute{
				Optional: true, Description: "Return only the permissions of this identity, given by the identity descriptor the feed lists it by (not the subject descriptor of a graph group).",
				Validators: []validator.String{stringNotWhiteSpace()},
			},
			"include_deleted_feeds": schema.BoolAttribute{
				Optional: true, Description: "Also find a deleted feed. The feed must then be given by name, not by ID.",
			},
			"permissions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The permissions of the feed.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"identity_descriptor": schema.StringAttribute{Computed: true, Description: "The descriptor of the user or group holding the role."},
						"identity_id":         schema.StringAttribute{Computed: true, Description: "The id of the identity; null unless include_ids is set."},
						"display_name":        schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
						"role":                schema.StringAttribute{Computed: true, Description: "The role: reader, contributor, collaborator, administrator, custom or none."},
						"is_inherited_role":   schema.BoolAttribute{Computed: true, Description: "Whether the role is inherited rather than set on the feed itself."},
					},
				},
			},
		},
	}
}

func (d *feedPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = feedReadOnlyClient(req.ProviderData, &resp.Diagnostics)
}

func feedPermissionsEntryObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"identity_descriptor": types.StringType,
		"identity_id":         types.StringType,
		"display_name":        types.StringType,
		"role":                types.StringType,
		"is_inherited_role":   types.BoolType,
	}}
}

func (d *feedPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state feedPermissionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || d.client.FeedClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_permissions.")
		return
	}

	feedID := state.FeedID.ValueString()
	var descriptor *string
	if !state.IdentityDescriptor.IsNull() && !state.IdentityDescriptor.IsUnknown() {
		v := state.IdentityDescriptor.ValueString()
		descriptor = &v
	}
	perms, err := d.client.FeedClient.GetFeedPermissions(d.client.Ctx, feedapi.GetFeedPermissionsArgs{
		FeedId:                      &feedID,
		Project:                     nilIfEmpty(state.ProjectID.ValueString()),
		IncludeIds:                  feedReadOnlyBoolPtr(state.IncludeIDs),
		ExcludeInheritedPermissions: feedReadOnlyBoolPtr(state.ExcludeInheritedPermissions),
		IdentityDescriptor:          descriptor,
		IncludeDeletedFeeds:         feedReadOnlyBoolPtr(state.IncludeDeletedFeeds),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading feed permissions", fmt.Sprintf("reading the permissions of feed %s: %s", feedID, err))
		return
	}

	entries := []feedPermissionsEntryModel{}
	if perms != nil {
		for _, p := range *perms {
			e := feedPermissionsEntryModel{
				IdentityDescriptor: feedReadOnlyString(p.IdentityDescriptor),
				IdentityID:         feedReadOnlyUUID(p.IdentityId),
				DisplayName:        feedReadOnlyString(p.DisplayName),
				Role:               types.StringNull(),
				IsInheritedRole:    feedReadOnlyBool(p.IsInheritedRole),
			}
			if p.Role != nil {
				e.Role = types.StringValue(string(*p.Role))
			}
			entries = append(entries, e)
		}
	}
	list, diags := types.ListValueFrom(ctx, feedPermissionsEntryObjectType(), entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.ID = types.StringValue(feedReadOnlyJoinID(state.ProjectID.ValueString(), feedID))
	state.Permissions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
