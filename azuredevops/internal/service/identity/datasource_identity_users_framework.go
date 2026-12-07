package identity

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &identityUsersDataSource{}
	_ datasource.DataSourceWithConfigure = &identityUsersDataSource{}
)

// identityUsersDataSource is the data source for betterado_identity_users: the
// ids of the user identities of a Microsoft Entra domain (tenant), read from
// GET _apis/identities?domainId=.
type identityUsersDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityUsersDataSource returns a new data source for betterado_identity_users.
func NewIdentityUsersDataSource() datasource.DataSource {
	return &identityUsersDataSource{}
}

type identityUsersModel struct {
	ID       types.String `tfsdk:"id"`
	DomainID types.String `tfsdk:"domain_id"`
	IDs      types.Set    `tfsdk:"ids"`
}

func (d *identityUsersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_users"
}

func (d *identityUsersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the ids of the user identities that belong to a Microsoft Entra domain (tenant id) in the organization. " +
			"Needs an organization backed by Microsoft Entra ID and a caller allowed to read identities across the domain; the service answers 403 otherwise.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The domain id.",
			},
			"domain_id": schema.StringAttribute{
				Required:    true,
				Validators:  identityMembershipIDValidators(),
				Description: "The Microsoft Entra tenant id (a GUID) whose user identities are listed.",
			},
			"ids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The identity ids (storage keys) of the users of the domain.",
			},
		},
	}
}

func (d *identityUsersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityUsersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_users data source Read: provider client not configured")
		return
	}

	var model identityUsersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	domainID, err := uuid.Parse(model.DomainID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid domain_id", fmt.Sprintf("domain_id %q is not a GUID: %v", model.DomainID.ValueString(), err))
		return
	}

	found, err := d.client.IdentityClient.GetUserIdentityIdsByDomainId(ctx, identity.GetUserIdentityIdsByDomainIdArgs{DomainId: &domainID})
	if err != nil {
		resp.Diagnostics.AddError("Read error", identityMembershipError("reading the user identities of domain "+domainID.String(), err))
		return
	}

	ids := []string{}
	if found != nil {
		for _, id := range *found {
			ids = append(ids, id.String())
		}
	}
	sort.Strings(ids)
	elems := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, types.StringValue(id))
	}
	set, diags := types.SetValue(types.StringType, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(domainID.String())
	model.IDs = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
