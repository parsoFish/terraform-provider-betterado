package feed

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var _ datasource.DataSource = &feedGlobalPermissionsDataSource{}

// feedGlobalPermissionsDataSource implements data.betterado_feed_global_permissions.
type feedGlobalPermissionsDataSource struct {
	client *client.AggregatedClient
}

// NewFeedGlobalPermissionsDataSource returns a new framework data source for
// data.betterado_feed_global_permissions.
func NewFeedGlobalPermissionsDataSource() datasource.DataSource {
	return &feedGlobalPermissionsDataSource{}
}

type feedGlobalPermissionsDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Permissions types.List   `tfsdk:"permissions"`
}

var feedGlobalPermissionAttrTypes = map[string]attr.Type{
	"identity_descriptor": types.StringType,
	"identity_id":         types.StringType,
	"role":                types.StringType,
}

func (d *feedGlobalPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_feed_global_permissions"
}

func (d *feedGlobalPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the organisation-wide Azure DevOps Artifacts roles: who may create feeds and who may administer every feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Always \"feed-global-permissions\".",
			},
			"permissions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The role assignments.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"identity_descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The identity descriptor the packaging service stores the role against.",
						},
						"identity_id": schema.StringAttribute{
							Computed:    true,
							Description: "The identity ID (UUID).",
						},
						"role": schema.StringAttribute{
							Computed:    true,
							Description: "The role: feedCreator, administrator, custom or none.",
						},
					},
				},
			},
		},
	}
}

func (d *feedGlobalPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *feedGlobalPermissionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider was not configured before reading data.betterado_feed_global_permissions.")
		return
	}
	perms, err := feedGlobalPermissionRead(ctx, d.client)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the organisation-wide feed roles: %s", err))
		return
	}

	objType := types.ObjectType{AttrTypes: feedGlobalPermissionAttrTypes}
	elems := []attr.Value{}
	if perms != nil {
		for i := range *perms {
			p := (*perms)[i]
			id := ""
			if p.IdentityId != nil {
				id = p.IdentityId.String()
			}
			obj, diags := types.ObjectValue(feedGlobalPermissionAttrTypes, map[string]attr.Value{
				"identity_descriptor": types.StringValue(feedViewDeref(p.IdentityDescriptor)),
				"identity_id":         types.StringValue(id),
				"role":                types.StringValue(feedGlobalPermissionRole(&p)),
			})
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			elems = append(elems, obj)
		}
	}
	list, diags := types.ListValue(objType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &feedGlobalPermissionsDataSourceModel{
		ID:          types.StringValue("feed-global-permissions"),
		Permissions: list,
	})...)
}
