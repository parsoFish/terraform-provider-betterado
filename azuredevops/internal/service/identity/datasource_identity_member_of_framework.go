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
	_ datasource.DataSource              = &identityMemberOfDataSource{}
	_ datasource.DataSourceWithConfigure = &identityMemberOfDataSource{}
)

// identityMemberOfDataSource is the data source for betterado_identity_member_of:
// the groups an identity belongs to (the upward direction), read from
// GET _apis/identities/{memberId}/membersOf[/{containerId}].
type identityMemberOfDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityMemberOfDataSource returns a new data source for betterado_identity_member_of.
func NewIdentityMemberOfDataSource() datasource.DataSource {
	return &identityMemberOfDataSource{}
}

type identityMemberOfModel struct {
	ID              types.String `tfsdk:"id"`
	MemberID        types.String `tfsdk:"member_id"`
	ContainerID     types.String `tfsdk:"container_id"`
	QueryMembership types.String `tfsdk:"query_membership"`
	MemberOf        types.Set    `tfsdk:"member_of"`
	IsMemberOf      types.Bool   `tfsdk:"is_member_of"`
}

func (d *identityMemberOfDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_member_of"
}

func (d *identityMemberOfDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the groups an identity belongs to, or checks one group, through the Azure DevOps Identity (IMS) membership routes. " +
			"The counterpart of betterado_identity_group_members in the other direction.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The member id, or `member_id/container_id` when `container_id` is set.",
			},
			"member_id": schema.StringAttribute{
				Required:    true,
				Validators:  identityMembershipIDValidators(),
				Description: "The identity id (a GUID) of the user or group whose memberships are read.",
			},
			"container_id": schema.StringAttribute{
				Optional:   true,
				Validators: identityMembershipIDValidators(),
				Description: "The identity id (a GUID) of one group to check. When set, `member_of` holds the group's descriptor if `member_id` belongs to it " +
					"(and is empty otherwise) and `is_member_of` is set.",
			},
			"query_membership": schema.StringAttribute{
				Optional:   true,
				Validators: identityMembershipQueryValidators(),
				Description: "How membership is expanded: one of `None`, `Direct`, `Expanded`, `ExpandedUp`, `ExpandedDown`. " +
					"The service default, `Direct`, applies when unset.",
			},
			"member_of": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The identity descriptors of the groups the member belongs to.",
			},
			"is_member_of": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether `member_id` belongs to the group `container_id`. Set only when `container_id` is set.",
			},
		},
	}
}

func (d *identityMemberOfDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityMemberOfDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_member_of data source Read: provider client not configured")
		return
	}

	var model identityMemberOfModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	memberID := model.MemberID.ValueString()
	query := identityMembershipQuery(model.QueryMembership)

	var descriptors *[]string
	if model.ContainerID.IsNull() {
		model.ID = types.StringValue(memberID)
		model.IsMemberOf = types.BoolNull()
		groups, err := d.client.IdentityClient.ReadMembersOf(ctx, identity.ReadMembersOfArgs{
			MemberId:        &memberID,
			QueryMembership: query,
		})
		if err != nil {
			resp.Diagnostics.AddError("Read error", identityMembershipError("reading the memberships of identity "+memberID, err))
			return
		}
		descriptors = groups
	} else {
		containerID := model.ContainerID.ValueString()
		model.ID = types.StringValue(memberID + "/" + containerID)
		found, err := d.client.IdentityClient.ReadMemberOf(ctx, identity.ReadMemberOfArgs{
			MemberId:        &memberID,
			ContainerId:     &containerID,
			QueryMembership: query,
		})
		if err != nil {
			resp.Diagnostics.AddError("Read error",
				identityMembershipError(fmt.Sprintf("checking whether identity %s is a member of %s", memberID, containerID), err))
			return
		}
		single := []string{}
		descriptor, isMemberOf := identityMembershipSingle(found)
		if isMemberOf {
			single = append(single, descriptor)
		}
		descriptors = &single
		model.IsMemberOf = types.BoolValue(isMemberOf)
	}

	set, diags := identityMembershipDescriptorSet(descriptors)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.MemberOf = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
