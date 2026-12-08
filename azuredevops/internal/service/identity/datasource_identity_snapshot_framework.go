package identity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &identitySnapshotDataSource{}
	_ datasource.DataSourceWithConfigure = &identitySnapshotDataSource{}
)

// identitySnapshotDataSource is the terraform-plugin-framework data source for
// betterado_identity_snapshot: a read-only snapshot of one identity scope.
type identitySnapshotDataSource struct {
	client *client.AggregatedClient
}

// NewIdentitySnapshotDataSource returns a new framework data source for betterado_identity_snapshot.
func NewIdentitySnapshotDataSource() datasource.DataSource {
	return &identitySnapshotDataSource{}
}

// identitySnapshotDataSourceModel is the tfsdk model of the data source.
type identitySnapshotDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	ScopeID     types.String `tfsdk:"scope_id"`
	Scopes      types.List   `tfsdk:"scopes"`
	Groups      types.List   `tfsdk:"groups"`
	IdentityIDs types.List   `tfsdk:"identity_ids"`
	Memberships types.List   `tfsdk:"memberships"`
}

func (d *identitySnapshotDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_snapshot"
}

func (d *identitySnapshotDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedBool := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: description}
	}
	computedStrings := func(description string) schema.ListAttribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: description}
	}

	resp.Schema = schema.Schema{
		Description: "Reads a snapshot of one Azure DevOps identity scope: the scope itself, " +
			"the groups in it, the identities in it and the memberships between them. " +
			"A project's scope is not its project ID; look it up with the `betterado_identity_scope` data source.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("The ID of the data source: the scope ID."),
			"scope_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the identity scope to take the snapshot of.",
				Validators:  []validator.String{validate.UUIDString()},
			},
			"scopes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The scope and the scopes under it, as the service returned them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                 computedString("The ID of the scope."),
					"name":               computedString("The name of the scope."),
					"scope_type":         computedString("The type of the scope, for example `teamProject`."),
					"local_scope_id":     computedString("The ID the owning service gives the scope; for a project scope, the project ID."),
					"parent_id":          computedString("The ID of the parent scope."),
					"securing_host_id":   computedString("The ID of the host that secures the scope."),
					"administrators":     computedString("The descriptor of the group that administers the scope."),
					"subject_descriptor": computedString("The subject descriptor of the scope."),
					"is_active":          computedBool("Whether the scope is active."),
					"is_global":          computedBool("Whether the scope is global."),
				}},
			},
			"groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The groups in the scope.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                  computedString("The ID of the group."),
					"name":                computedString("The display name of the group, as its source identity provider gave it."),
					"custom_display_name": computedString("The custom display name of the group, if one was set."),
					"descriptor":          computedString("The descriptor of the group."),
					"subject_descriptor":  computedString("The subject descriptor of the group."),
					"social_descriptor":   computedString("The social descriptor of the group."),
					"master_id":           computedString("The master ID of the group."),
					"is_active":           computedBool("Whether the group has a membership in any group of the organization."),
					"is_container":        computedBool("Whether the identity is a group."),
					"meta_type_id":        schema.Int64Attribute{Computed: true, Description: "The meta type ID of the group."},
					"resource_version":    schema.Int64Attribute{Computed: true, Description: "The resource version of the group."},
					"unique_user_id":      schema.Int64Attribute{Computed: true, Description: "The unique user ID of the group."},
					"member_ids":          computedStrings("The IDs of the members of the group."),
					"members":             computedStrings("The descriptors of the members of the group."),
					"member_of":           computedStrings("The descriptors of the groups the group is a member of."),
				}},
			},
			"identity_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the identities in the scope.",
			},
			"memberships": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The memberships in the scope.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"queried_id": computedString("The ID of the identity the membership was queried for."),
					"id":         computedString("The ID of the group the identity is a member of."),
					"descriptor": computedString("The descriptor of the group the identity is a member of."),
					"active":     computedBool("Whether the membership is active."),
				}},
			},
		},
	}
}

func (d *identitySnapshotDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identitySnapshotDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_snapshot data source Read: provider client not configured")
		return
	}

	var config identitySnapshotDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scopeID := config.ScopeID.ValueString()
	snapshot, err := d.client.IdentityClient.GetIdentitySnapshot(d.client.Ctx, identity.GetIdentitySnapshotArgs{
		ScopeId: &scopeID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Failed to get the identity snapshot of scope %s. Error: %v", scopeID, err))
		return
	}
	if snapshot == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("The service returned no identity snapshot for scope %s.", scopeID))
		return
	}

	state, diags := flattenIdentitySnapshot(ctx, scopeID, snapshot)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
