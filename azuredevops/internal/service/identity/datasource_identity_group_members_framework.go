package identity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &identityGroupMembersDataSource{}
	_ datasource.DataSourceWithConfigure = &identityGroupMembersDataSource{}
)

// identityGroupMembersDataSource is the data source for
// betterado_identity_group_members: the legacy (IMS) membership of a container
// identity, read from GET _apis/identities/{containerId}/members[/{memberId}].
type identityGroupMembersDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityGroupMembersDataSource returns a new data source for betterado_identity_group_members.
func NewIdentityGroupMembersDataSource() datasource.DataSource {
	return &identityGroupMembersDataSource{}
}

type identityGroupMembersModel struct {
	ID              types.String `tfsdk:"id"`
	ContainerID     types.String `tfsdk:"container_id"`
	MemberID        types.String `tfsdk:"member_id"`
	QueryMembership types.String `tfsdk:"query_membership"`
	Members         types.Set    `tfsdk:"members"`
	IsMember        types.Bool   `tfsdk:"is_member"`
}

func (d *identityGroupMembersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_group_members"
}

func (d *identityGroupMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the members of an identity group, or checks one member, through the Azure DevOps Identity (IMS) membership routes. " +
			"Unlike betterado_group_membership it takes an identity id rather than a graph descriptor, supports transitive queries and returns identity descriptors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The container id, or `container_id/member_id` when `member_id` is set.",
			},
			"container_id": schema.StringAttribute{
				Required:    true,
				Validators:  identityMembershipIDValidators(),
				Description: "The identity id (a GUID) of the group whose members are read.",
			},
			"member_id": schema.StringAttribute{
				Optional:   true,
				Validators: identityMembershipIDValidators(),
				Description: "The identity id (a GUID) of one member to check. When set, `members` holds the member's descriptor if it belongs to the group " +
					"(and is empty otherwise) and `is_member` is set.",
			},
			"query_membership": schema.StringAttribute{
				Optional:   true,
				Validators: identityMembershipQueryValidators(),
				Description: "How membership is expanded: one of `None`, `Direct`, `Expanded`, `ExpandedUp`, `ExpandedDown`. " +
					"The service default, `Direct`, applies when unset.",
			},
			"members": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The identity descriptors of the members.",
			},
			"is_member": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether `member_id` belongs to the group. Set only when `member_id` is set.",
			},
		},
	}
}

func (d *identityGroupMembersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityGroupMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_group_members data source Read: provider client not configured")
		return
	}

	var model identityGroupMembersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	containerID := model.ContainerID.ValueString()
	query := identityMembershipQuery(model.QueryMembership)

	var descriptors *[]string
	if model.MemberID.IsNull() {
		model.ID = types.StringValue(containerID)
		model.IsMember = types.BoolNull()
		members, err := d.client.IdentityClient.ReadMembers(ctx, identity.ReadMembersArgs{
			ContainerId:     &containerID,
			QueryMembership: query,
		})
		if err != nil {
			resp.Diagnostics.AddError("Read error", identityMembershipError("reading the members of identity "+containerID, err))
			return
		}
		descriptors = members
	} else {
		memberID := model.MemberID.ValueString()
		model.ID = types.StringValue(containerID + "/" + memberID)
		found, err := d.client.IdentityClient.ReadMember(ctx, identity.ReadMemberArgs{
			ContainerId:     &containerID,
			MemberId:        &memberID,
			QueryMembership: query,
		})
		if err != nil {
			resp.Diagnostics.AddError("Read error",
				identityMembershipError(fmt.Sprintf("checking whether identity %s is a member of %s", memberID, containerID), err))
			return
		}
		single := []string{}
		descriptor, isMember := identityMembershipSingle(found)
		if isMember {
			single = append(single, descriptor)
		}
		descriptors = &single
		model.IsMember = types.BoolValue(isMember)
	}

	set, diags := identityMembershipDescriptorSet(descriptors)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Members = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
