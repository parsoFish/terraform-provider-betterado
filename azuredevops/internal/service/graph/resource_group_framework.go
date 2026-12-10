package graph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// ── Resource struct ───────────────────────────────────────────────────────────

// compile-time interface checks
var (
	_ resource.Resource                     = (*GroupResource)(nil)
	_ resource.ResourceWithConfigure        = (*GroupResource)(nil)
	_ resource.ResourceWithConfigValidators = (*GroupResource)(nil)
	_ resource.ResourceWithImportState      = (*GroupResource)(nil)
)

// GroupResource is the terraform-plugin-framework implementation of betterado_group.
type GroupResource struct {
	client *client.AggregatedClient
}

// NewGroupResource returns a new resource.Resource for betterado_group.
func NewGroupResource() resource.Resource {
	return &GroupResource{}
}

// groupResourceModel maps the schema data to Go types.
type groupResourceModel struct {
	// ID (descriptor) is used as the Terraform resource ID.
	ID            types.String `tfsdk:"id"`
	Scope         types.String `tfsdk:"scope"`
	OriginID      types.String `tfsdk:"origin_id"`
	Mail          types.String `tfsdk:"mail"`
	DisplayName   types.String `tfsdk:"display_name"`
	Description   types.String `tfsdk:"description"`
	Members       types.Set    `tfsdk:"members"`
	URL           types.String `tfsdk:"url"`
	Origin        types.String `tfsdk:"origin"`
	SubjectKind   types.String `tfsdk:"subject_kind"`
	Domain        types.String `tfsdk:"domain"`
	PrincipalName types.String `tfsdk:"principal_name"`
	Descriptor    types.String `tfsdk:"descriptor"`
	GroupID       types.String `tfsdk:"group_id"`
	// MemberOf holds the descriptors of the groups this group is a direct member of.
	MemberOf  types.Set  `tfsdk:"member_of"`
	IsDeleted types.Bool `tfsdk:"is_deleted"`
}

// Metadata sets the type name for the resource.
func (r *GroupResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_group"
}

// Schema defines the terraform schema for the resource.
func (r *GroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupUseStateForUnknown(),
				},
			},
			"scope": schema.StringAttribute{
				Optional: true,
				PlanModifiers: []planmodifier.String{
					groupRequiresReplace(),
				},
				Validators: []schemavalidator.String{
					stringvalidator.LengthAtLeast(1),
					validate.UUIDString(),
				},
				Description: "The GUID (UUID) of the project that the group is scoped to. If not set, the group is global.",
			},
			"origin_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupRequiresReplace(),
					groupUseStateForUnknown(),
				},
				Validators: []schemavalidator.String{
					stringvalidator.LengthAtLeast(1),
				},
				Description: "The OriginID for the group when creating from an external source. Conflicts with mail, display_name, and scope.",
			},
			"mail": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupRequiresReplace(),
					groupUseStateForUnknown(),
				},
				Validators: []schemavalidator.String{
					stringvalidator.LengthAtLeast(1),
				},
				Description: "The mail address for the group when creating from an email address. Conflicts with origin_id, display_name, and scope.",
			},
			"display_name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []schemavalidator.String{
					stringvalidator.LengthAtLeast(1),
				},
				Description: "The display name of the group. Conflicts with origin_id and mail.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "The description of the group.",
			},
			"members": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Set{
					groupSetUseStateForUnknown(),
				},
				Description: "A set of descriptors of subjects (groups/users) to add as members.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL to the group entity.",
			},
			"origin": schema.StringAttribute{
				Computed:    true,
				Description: "The identity store that is the origin for the group.",
			},
			"subject_kind": schema.StringAttribute{
				Computed:    true,
				Description: "Subject kind of the group.",
			},
			"domain": schema.StringAttribute{
				Computed:    true,
				Description: "The domain of the group.",
			},
			"principal_name": schema.StringAttribute{
				Computed:    true,
				Description: "The principal name of the group.",
			},
			"descriptor": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupUseStateForUnknown(),
					groupRequiresReplace(),
				},
				Validators: []schemavalidator.String{
					groupDescriptor(),
				},
				Description: "The descriptor is the primary way to reference the graph subject while the system is running. It is assigned by the service; set it only to create the group under a descriptor you choose (vssgp. followed by the base64url encoding of a group SID), and changing it replaces the group.",
			},
			"group_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupUseStateForUnknown(),
					groupRequiresReplace(),
				},
				Validators: []schemavalidator.String{
					validate.UUIDString(),
				},
				Description: "The unique identifier for the group (storage key UUID). When set, the group is created with this storage key; changing it replaces the group.",
			},
			"member_of": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "A set of descriptors of groups this group is a direct member of. The group joins them when it is created and the set is reconciled on update. Only the listed groups are managed: memberships the service adds on its own (such as Project Valid Users) and memberships managed by betterado_group_membership are left alone, and a group is not imported with a member_of.",
			},
			"is_deleted": schema.BoolAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
				Description: "Whether the group has been deleted. A deleted group is removed from state on refresh, so this is false for every managed group.",
			},
		},
	}
}

// ConfigValidators returns resource-level validators that enforce the
// ConflictsWith constraints provider 2.0.2 enforced on origin_id, mail, and display_name:
//   - origin_id, mail, and display_name all conflict with each other
//   - origin_id conflicts with scope
//   - mail conflicts with scope
func (r *GroupResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		// origin_id, mail, and display_name all conflict with each other.
		resourcevalidator.Conflicting(
			path.MatchRoot("origin_id"),
			path.MatchRoot("mail"),
			path.MatchRoot("display_name"),
		),
		// origin_id and mail additionally conflict with scope.
		resourcevalidator.Conflicting(
			path.MatchRoot("origin_id"),
			path.MatchRoot("scope"),
		),
		resourcevalidator.Conflicting(
			path.MatchRoot("mail"),
			path.MatchRoot("scope"),
		),
	}
}

// Configure stores the AggregatedClient for use in CRUD methods.
func (r *GroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// Create creates a new ADO group.
func (r *GroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Resolve scope -> scopeDescriptor
	var scopeDescriptor *string
	if !plan.Scope.IsNull() && !plan.Scope.IsUnknown() && plan.Scope.ValueString() != "" {
		scopeUid, err := uuid.Parse(plan.Scope.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid scope UUID", fmt.Sprintf("Parsing scope: %+v", err))
			return
		}
		desc, err := r.client.GraphClient.GetDescriptor(ctx, graph.GetDescriptorArgs{
			StorageKey: &scopeUid,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to get scope descriptor", err.Error())
			return
		}
		scopeDescriptor = desc.Value
	}

	storageKey, diags := groupStorageKeyFromPlan(plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	parents, diags := groupMemberOfFromPlan(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var grp *graph.GraphGroup

	switch {
	case !plan.DisplayName.IsNull() && !plan.DisplayName.IsUnknown() && plan.DisplayName.ValueString() != "":
		description := ""
		if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
			description = plan.Description.ValueString()
		}
		g, err := r.client.GraphClient.CreateGroupVsts(ctx, graph.CreateGroupVstsArgs{
			CreationContext: &graph.GraphGroupVstsCreationContext{
				StorageKey:  storageKey,
				DisplayName: converter.String(plan.DisplayName.ValueString()),
				Description: converter.String(description),
				Descriptor:  knownString(plan.Descriptor),
			},
			ScopeDescriptor:  scopeDescriptor,
			GroupDescriptors: parents,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to create group by display name", err.Error())
			return
		}
		grp = g

	case !plan.OriginID.IsNull() && !plan.OriginID.IsUnknown() && plan.OriginID.ValueString() != "":
		g, err := r.client.GraphClient.CreateGroupOriginId(ctx, graph.CreateGroupOriginIdArgs{
			CreationContext: &graph.GraphGroupOriginIdCreationContext{
				StorageKey: storageKey,
				OriginId:   converter.String(plan.OriginID.ValueString()),
			},
			ScopeDescriptor:  scopeDescriptor,
			GroupDescriptors: parents,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to create group by origin_id", err.Error())
			return
		}
		grp = g

	case !plan.Mail.IsNull() && !plan.Mail.IsUnknown() && plan.Mail.ValueString() != "":
		g, err := r.client.GraphClient.CreateGroupMailAddress(ctx, graph.CreateGroupMailAddressArgs{
			CreationContext: &graph.GraphGroupMailAddressCreationContext{
				StorageKey:  storageKey,
				MailAddress: converter.String(plan.Mail.ValueString()),
			},
			ScopeDescriptor:  scopeDescriptor,
			GroupDescriptors: parents,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to create group by mail", err.Error())
			return
		}
		grp = g

	default:
		resp.Diagnostics.AddError("Invalid group config", "One of display_name, origin_id, or mail must be set")
		return
	}

	// Add members if specified.
	if !plan.Members.IsNull() && !plan.Members.IsUnknown() {
		var memberList []string
		resp.Diagnostics.Append(plan.Members.ElementsAs(ctx, &memberList, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(memberList) > 0 {
			members := expandGroupMembersFromList(*grp.Descriptor, memberList)
			if err := addMembers(ctx, r.client, &members); err != nil {
				resp.Diagnostics.AddError("Failed to add members", fmt.Sprintf("adding group memberships during create: %+v", err))
				return
			}
		}
	}

	// Read back the group and set state.
	newState, stateDiags := r.readConverged(ctx, *grp.Descriptor, plan, false)
	resp.Diagnostics.Append(stateDiags...)
	if resp.Diagnostics.HasError() {
		// The group exists: keep it in state (tainted) so a failed convergence does
		// not orphan it. A failed read returns an empty model and sets nothing.
		if !newState.Descriptor.IsNull() {
			resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
		}
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Read reads the current state of the group from ADO.
func (r *GroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()

	grp, err := r.client.GraphClient.GetGroup(ctx, graph.GetGroupArgs{
		GroupDescriptor: converter.String(descriptor),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read group", err.Error())
		return
	}

	if grp.IsDeleted != nil && *grp.IsDeleted {
		resp.State.RemoveResource(ctx)
		return
	}

	newState, stateDiags := r.readGroupIntoModel(ctx, descriptor, state)
	resp.Diagnostics.Append(stateDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// ImportState adopts an existing group; the import id is the group descriptor.
func (r *GroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// Update updates the group in ADO.
func (r *GroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()

	// Update display_name / description if changed.
	if err := r.patchGroup(ctx, descriptor, plan, state); err != nil {
		resp.Diagnostics.AddError("Failed to update group", err.Error())
		return
	}

	// Update parent groups if changed.
	if !plan.MemberOf.Equal(state.MemberOf) {
		if err := r.updateMemberOf(ctx, descriptor, plan.MemberOf, state.MemberOf); err != nil {
			resp.Diagnostics.AddError("Failed to update member_of", err.Error())
			return
		}
	}

	// Update members if changed.
	if !plan.Members.Equal(state.Members) {
		var planMembers, stateMembers []string
		resp.Diagnostics.Append(plan.Members.ElementsAs(ctx, &planMembers, false)...)
		resp.Diagnostics.Append(state.Members.ElementsAs(ctx, &stateMembers, false)...)
		if resp.Diagnostics.HasError() {
			return
		}

		planSet := toStringSet(planMembers)
		stateSet := toStringSet(stateMembers)

		var toAdd, toRemove []string
		for mbr := range planSet {
			if !stateSet[mbr] {
				toAdd = append(toAdd, mbr)
			}
		}
		for mbr := range stateSet {
			if !planSet[mbr] {
				toRemove = append(toRemove, mbr)
			}
		}

		toAddList := expandGroupMembersFromList(descriptor, toAdd)
		toRemoveList := expandGroupMembersFromList(descriptor, toRemove)
		if err := applyMembershipUpdate(ctx, r.client, &toAddList, &toRemoveList); err != nil {
			resp.Diagnostics.AddError("Failed to update members", err.Error())
			return
		}
	}

	// Read back and set state.
	newState, stateDiags := r.readConverged(ctx, descriptor, plan, plan.Description.IsNull() && !state.Description.IsNull())
	resp.Diagnostics.Append(stateDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Delete removes the group from ADO.
func (r *GroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()

	err := r.client.GraphClient.DeleteGroup(ctx, graph.DeleteGroupArgs{
		GroupDescriptor: converter.String(descriptor),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			// already deleted -- treat as success per AC3
			return
		}
		resp.Diagnostics.AddError("Failed to delete group", err.Error())
		return
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// readGroupIntoModel reads the group from ADO and populates a groupResourceModel.
// It preserves user-supplied values from current where appropriate.
func (r *GroupResource) readGroupIntoModel(ctx context.Context, descriptor string, current groupResourceModel) (groupResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	grp, err := r.client.GraphClient.GetGroup(ctx, graph.GetGroupArgs{
		GroupDescriptor: converter.String(descriptor),
	})
	if err != nil {
		diags.AddError("Failed to read group", err.Error())
		return groupResourceModel{}, diags
	}

	// Read members.
	members, err := groupReadMembers(ctx, descriptor, r.client)
	if err != nil {
		diags.AddError("Failed to read group members", err.Error())
		return groupResourceModel{}, diags
	}

	memberVals := make([]attr.Value, len(*members))
	for i, mbr := range *members {
		memberVals[i] = types.StringValue(*mbr.MemberDescriptor)
	}
	membersSet, setDiags := types.SetValue(types.StringType, memberVals)
	diags.Append(setDiags...)
	if diags.HasError() {
		return groupResourceModel{}, diags
	}

	// Fetch storage key for group_id.
	storageKey, err := r.client.GraphClient.GetStorageKey(ctx, graph.GetStorageKeyArgs{
		SubjectDescriptor: grp.Descriptor,
	})
	if err != nil {
		diags.AddError("Failed to read group storage key", err.Error())
		return groupResourceModel{}, diags
	}
	groupID := types.StringNull()
	if storageKey != nil && storageKey.Value != nil {
		groupID = types.StringValue(storageKey.Value.String())
	}

	// Read the groups this group is directly a member of.
	parents, err := groupReadParents(ctx, descriptor, r.client)
	if err != nil {
		diags.AddError("Failed to read group parent memberships", err.Error())
		return groupResourceModel{}, diags
	}
	memberOfSet, setDiags := managedParents(current.MemberOf, parents)
	diags.Append(setDiags...)
	if diags.HasError() {
		return groupResourceModel{}, diags
	}

	// Derive scope from domain.
	var scope types.String
	var domainPID string
	if grp.Domain != nil {
		domainPID = domain2ProjectID(*grp.Domain)
	}
	switch {
	case domainPID != "":
		scope = types.StringValue(domainPID)
	case !current.Scope.IsNull() && !current.Scope.IsUnknown():
		scope = current.Scope
	default:
		scope = types.StringNull()
	}

	m := groupResourceModel{
		ID:         types.StringValue(descriptor),
		Descriptor: types.StringValue(descriptor),
		Scope:      scope,
		GroupID:    groupID,
		Members:    membersSet,
		MemberOf:   memberOfSet,
		IsDeleted:  types.BoolValue(grp.IsDeleted != nil && *grp.IsDeleted),
	}

	if grp.DisplayName != nil {
		m.DisplayName = types.StringValue(*grp.DisplayName)
	} else {
		m.DisplayName = types.StringNull()
	}
	// description is Optional (not Computed): if ADO returns "" and the user
	// did not set description, preserve null to avoid a plan-vs-state inconsistency.
	switch {
	case grp.Description != nil && *grp.Description != "":
		m.Description = types.StringValue(*grp.Description)
	case !current.Description.IsNull() && !current.Description.IsUnknown():
		// User explicitly set description (possibly to ""); keep their value.
		m.Description = current.Description
	default:
		m.Description = types.StringNull()
	}
	if grp.Url != nil {
		m.URL = types.StringValue(*grp.Url)
	} else {
		m.URL = types.StringNull()
	}
	if grp.Origin != nil {
		m.Origin = types.StringValue(*grp.Origin)
	} else {
		m.Origin = types.StringNull()
	}
	switch {
	case grp.OriginId != nil:
		m.OriginID = types.StringValue(*grp.OriginId)
	case !current.OriginID.IsNull() && !current.OriginID.IsUnknown():
		m.OriginID = current.OriginID
	default:
		m.OriginID = types.StringNull()
	}
	if grp.SubjectKind != nil {
		m.SubjectKind = types.StringValue(*grp.SubjectKind)
	} else {
		m.SubjectKind = types.StringNull()
	}
	if grp.Domain != nil {
		m.Domain = types.StringValue(*grp.Domain)
	} else {
		m.Domain = types.StringNull()
	}
	switch {
	case grp.MailAddress != nil:
		m.Mail = types.StringValue(*grp.MailAddress)
	case !current.Mail.IsNull() && !current.Mail.IsUnknown():
		m.Mail = current.Mail
	default:
		m.Mail = types.StringNull()
	}
	if grp.PrincipalName != nil {
		m.PrincipalName = types.StringValue(*grp.PrincipalName)
	} else {
		m.PrincipalName = types.StringNull()
	}

	return m, diags
}

// patchGroup sends a JSON-patch update for the display_name / description that
// differ between plan and state. A description removed from configuration is
// sent as an empty string, the only way the API clears it.
func (r *GroupResource) patchGroup(ctx context.Context, descriptor string, plan, state groupResourceModel) error {
	var patchOps []webapi.JsonPatchOperation
	if !plan.DisplayName.IsNull() && !plan.DisplayName.IsUnknown() && !plan.DisplayName.Equal(state.DisplayName) {
		patchOps = append(patchOps, webapi.JsonPatchOperation{
			Op:    &webapi.OperationValues.Replace,
			From:  nil,
			Path:  converter.String("/displayName"),
			Value: plan.DisplayName.ValueString(),
		})
	}
	if !plan.Description.IsUnknown() && !plan.Description.Equal(state.Description) {
		patchOps = append(patchOps, webapi.JsonPatchOperation{
			Op:    &webapi.OperationValues.Replace,
			From:  nil,
			Path:  converter.String("/description"),
			Value: plan.Description.ValueString(),
		})
	}
	if len(patchOps) == 0 {
		return nil
	}

	_, err := r.client.GraphClient.UpdateGroup(ctx, graph.UpdateGroupArgs{
		GroupDescriptor: converter.String(descriptor),
		PatchDocument:   &patchOps,
	})
	return err
}

// updateMemberOf makes the group a direct member of exactly the planned parent
// groups, adding and removing only the difference from state.
func (r *GroupResource) updateMemberOf(ctx context.Context, descriptor string, plan, state types.Set) error {
	var planParents, stateParents []string
	if !plan.IsNull() && !plan.IsUnknown() {
		if diags := plan.ElementsAs(ctx, &planParents, false); diags.HasError() {
			return fmt.Errorf("reading planned member_of: %s", diags.Errors()[0].Detail())
		}
	}
	if !state.IsNull() && !state.IsUnknown() {
		if diags := state.ElementsAs(ctx, &stateParents, false); diags.HasError() {
			return fmt.Errorf("reading prior member_of: %s", diags.Errors()[0].Detail())
		}
	}
	planSet := toStringSet(planParents)
	stateSet := toStringSet(stateParents)

	var toAdd, toRemove []graph.GraphMembership
	for _, parent := range planParents {
		if !stateSet[parent] {
			toAdd = append(toAdd, parentMembership(parent, descriptor))
		}
	}
	for _, parent := range stateParents {
		if !planSet[parent] {
			toRemove = append(toRemove, parentMembership(parent, descriptor))
		}
	}
	if err := applyMembershipUpdate(ctx, r.client, &toAdd, &toRemove); err != nil {
		return err
	}
	return r.waitParentsRemoved(ctx, descriptor, toRemove)
}

// managedParents narrows the parent groups the service reports to the ones the
// configuration manages: the service adds memberships of its own, so member_of
// is only compared on the descriptors the user listed. It stays null when the
// user manages none.
func managedParents(managed types.Set, actual []string) (types.Set, diag.Diagnostics) {
	if managed.IsNull() || managed.IsUnknown() {
		return types.SetNull(types.StringType), nil
	}
	have := toStringSet(actual)
	vals := make([]attr.Value, 0, len(managed.Elements()))
	for _, el := range managed.Elements() {
		if s, ok := el.(types.String); ok && have[s.ValueString()] {
			vals = append(vals, s)
		}
	}
	return types.SetValue(types.StringType, vals)
}

// parentMembership is the membership of child in the group parent.
func parentMembership(parent, child string) graph.GraphMembership {
	return graph.GraphMembership{ContainerDescriptor: &parent, MemberDescriptor: &child}
}

// knownString returns a pointer to v when it holds a non-empty known value.
func knownString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	return converter.String(v.ValueString())
}

// groupStorageKeyFromPlan parses the caller-chosen group_id, if any.
func groupStorageKeyFromPlan(plan groupResourceModel) (*uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics
	raw := knownString(plan.GroupID)
	if raw == nil {
		return nil, diags
	}
	key, err := uuid.Parse(*raw)
	if err != nil {
		diags.AddError("Invalid group_id", fmt.Sprintf("Parsing group_id: %+v", err))
		return nil, diags
	}
	return &key, diags
}

// groupMemberOfFromPlan returns the parent group descriptors to join on creation.
func groupMemberOfFromPlan(ctx context.Context, plan groupResourceModel) (*[]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if plan.MemberOf.IsNull() || plan.MemberOf.IsUnknown() {
		return nil, diags
	}
	var parents []string
	diags.Append(plan.MemberOf.ElementsAs(ctx, &parents, false)...)
	if diags.HasError() || len(parents) == 0 {
		return nil, diags
	}
	return &parents, diags
}

// toStringSet converts a slice to a set map for diffing.
func toStringSet(s []string) map[string]bool {
	result := make(map[string]bool, len(s))
	for _, v := range s {
		result[v] = true
	}
	return result
}

// expandGroupMembersFromList converts a list of member descriptors to GraphMembership entries.
func expandGroupMembersFromList(groupDescriptor string, members []string) []graph.GraphMembership {
	result := make([]graph.GraphMembership, len(members))
	for i, mbr := range members {
		mbr := mbr
		result[i] = graph.GraphMembership{
			ContainerDescriptor: &groupDescriptor,
			MemberDescriptor:    &mbr,
		}
	}
	return result
}
