package graph

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// ── Default helpers ───────────────────────────────────────────────────────────

// staticStringDefault returns a defaults.String that always sets a fixed string value.
type staticStringDefault struct{ value string }

func staticModeDefault(v string) defaults.String { return staticStringDefault{value: v} }

func (d staticStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d staticStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to `%s`", d.value)
}

func (d staticStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// groupMembershipDefaultMode is the mode a membership resource has unless the
// configuration says otherwise.
const groupMembershipDefaultMode = "add"

// compile-time interface checks
var (
	_ resource.Resource              = (*GroupMembershipResource)(nil)
	_ resource.ResourceWithConfigure = (*GroupMembershipResource)(nil)

	_ resource.ResourceWithImportState = (*GroupMembershipResource)(nil)
)

// GroupMembershipResource is the terraform-plugin-framework implementation of
// betterado_group_membership.
type GroupMembershipResource struct {
	client *client.AggregatedClient
}

// NewGroupMembershipResource returns a new resource.Resource for betterado_group_membership.
func NewGroupMembershipResource() resource.Resource {
	return &GroupMembershipResource{}
}

// groupMembershipResourceModel maps the schema data to Go types.
type groupMembershipResourceModel struct {
	ID      types.String `tfsdk:"id"`
	Group   types.String `tfsdk:"group"`
	Mode    types.String `tfsdk:"mode"`
	Members types.Set    `tfsdk:"members"`
}

// Metadata sets the type name for this resource.
func (r *GroupMembershipResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_group_membership"
}

// Schema defines the Terraform schema for betterado_group_membership.
func (r *GroupMembershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages group memberships in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					groupUseStateForUnknown(),
				},
			},
			"group": schema.StringAttribute{
				Required:    true,
				Description: "The descriptor of the group to manage memberships for.",
				PlanModifiers: []planmodifier.String{
					groupRequiresReplace(),
				},
				Validators: []schemavalidator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"mode": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  staticModeDefault(groupMembershipDefaultMode),
				Validators: []schemavalidator.String{
					stringvalidator.OneOfCaseInsensitive("add", "overwrite"),
				},
				Description: "The mode to use when managing memberships. Valid values are 'add' and 'overwrite'. Defaults to 'add'.",
			},
			"members": schema.SetAttribute{
				ElementType: types.StringType,
				Required:    true,
				Description: "A set of descriptors of subjects (groups/users) to make members of the group.",
			},
		},
	}
}

// Configure stores the AggregatedClient for use in CRUD methods.
func (r *GroupMembershipResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ImportState imports the memberships of a group by its descriptor. The
// imported resource is in the default "add" mode and tracks every current
// member of the group (members stay null here so Read adopts them all).
func (r *GroupMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	descriptor := strings.TrimSpace(req.ID)
	if descriptor == "" {
		resp.Diagnostics.AddError("Invalid import ID", "the import ID must be the descriptor of the group, for example vssgp.Uy0x...")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), descriptor)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group"), descriptor)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("mode"), groupMembershipDefaultMode)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("members"), types.SetNull(types.StringType))...)
}

// Create implements the create CRUD operation for betterado_group_membership.
func (r *GroupMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group := plan.Group.ValueString()
	mode := plan.Mode.ValueString()

	var membersToAdd []string
	resp.Diagnostics.Append(plan.Members.ElementsAs(ctx, &membersToAdd, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// In overwrite mode, compute the set of members to remove (those that exist
	// in ADO but are not in the desired set).
	membersToRemove := []string{}
	if strings.EqualFold("overwrite", mode) {
		existing, err := getGroupMemberships(ctx, r.client, group)
		if err != nil {
			resp.Diagnostics.AddError("Failed to read existing memberships", fmt.Sprintf("reading group memberships during create: %+v", err))
			return
		}
		desiredSet := toStringSet(membersToAdd)
		for _, m := range *existing {
			if !desiredSet[*m.MemberDescriptor] {
				membersToRemove = append(membersToRemove, *m.MemberDescriptor)
			}
		}
	}

	toAdd := expandGroupMembersFromList(group, membersToAdd)
	toRemove := expandGroupMembersFromList(group, membersToRemove)
	if err := applyMembershipUpdate(ctx, r.client, &toAdd, &toRemove); err != nil {
		resp.Diagnostics.AddError("Failed to apply membership update", fmt.Sprintf("adding group memberships during create: %+v", err))
		return
	}

	if err := r.waitForMembershipSync(ctx, group, membersToAdd, membersToRemove, 2); err != nil {
		resp.Diagnostics.AddError("Timeout waiting for membership sync", err.Error())
		return
	}

	// Use the group descriptor as the resource ID (memberships are tied to the group).
	plan.ID = types.StringValue(group)

	newState, gone, diags := r.settledMembershipsIntoModel(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.Diagnostics.AddError("Group not found", fmt.Sprintf("group %q was not found after its memberships were created", group))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Read reads the current membership state from ADO.
func (r *GroupMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	newState, gone, diags := r.readMembershipsIntoModel(ctx, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		// The group was deleted outside Terraform: its memberships went with it.
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Update updates the membership set in ADO.
func (r *GroupMembershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group := state.ID.ValueString()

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

	toAddList := expandGroupMembersFromList(group, toAdd)
	toRemoveList := expandGroupMembersFromList(group, toRemove)
	if err := applyMembershipUpdate(ctx, r.client, &toAddList, &toRemoveList); err != nil {
		resp.Diagnostics.AddError("Failed to update group memberships", err.Error())
		return
	}

	if err := r.waitForMembershipSync(ctx, group, toAdd, toRemove, 3); err != nil {
		resp.Diagnostics.AddError("Timeout waiting for membership sync", err.Error())
		return
	}

	plan.ID = state.ID
	newState, gone, diags := r.settledMembershipsIntoModel(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.Diagnostics.AddError("Group not found", fmt.Sprintf("group %q was not found after its memberships were updated", group))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Delete removes the memberships tracked in state from the group.
func (r *GroupMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group := state.ID.ValueString()

	var membersToRemove []string
	resp.Diagnostics.Append(state.Members.ElementsAs(ctx, &membersToRemove, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	toRemove := expandGroupMembersFromList(group, membersToRemove)
	if err := removeMembers(ctx, r.client, &toRemove); err != nil {
		resp.Diagnostics.AddError("Failed to remove group memberships", fmt.Sprintf("removing group memberships during delete: %+v", err))
		return
	}

	if err := r.waitForMembershipSync(ctx, group, nil, membersToRemove, 2); err != nil {
		resp.Diagnostics.AddError("Timeout waiting for membership sync after delete", err.Error())
		return
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// readMembershipsIntoModel reads the current memberships from ADO and populates
// a groupMembershipResourceModel, respecting the mode setting. gone is true
// when the group no longer exists, so the caller can drop the resource.
func (r *GroupMembershipResource) readMembershipsIntoModel(ctx context.Context, current groupMembershipResourceModel) (model groupMembershipResourceModel, gone bool, diags diag.Diagnostics) {
	group := current.Group.ValueString()
	mode := current.Mode.ValueString()

	actualMemberships, err := getGroupMemberships(ctx, r.client, group)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return groupMembershipResourceModel{}, true, diags
		}
		diags.AddError("Failed to read group memberships", fmt.Sprintf("reading group memberships during read: %+v", err))
		return groupMembershipResourceModel{}, false, diags
	}

	// Determine which members to track in state based on mode:
	// - overwrite: track ALL members ADO returns
	// - add: track ONLY members that are in the current state (we only manage
	//   those we explicitly added); a null set (a fresh import) adopts them all
	var stateMembers []string
	memberDiags := current.Members.ElementsAs(ctx, &stateMembers, false)
	diags.Append(memberDiags...)
	if diags.HasError() {
		return groupMembershipResourceModel{}, false, diags
	}
	stateMembersSet := toStringSet(stateMembers)
	adoptAll := strings.EqualFold("overwrite", mode) || current.Members.IsNull()

	members := []string{}
	for _, m := range *actualMemberships {
		if adoptAll || stateMembersSet[*m.MemberDescriptor] {
			members = append(members, *m.MemberDescriptor)
		}
	}

	memberVals := make([]attr.Value, len(members))
	for i, mbr := range members {
		memberVals[i] = types.StringValue(mbr)
	}
	membersSet, setDiags := types.SetValue(types.StringType, memberVals)
	diags.Append(setDiags...)
	if diags.HasError() {
		return groupMembershipResourceModel{}, false, diags
	}

	return groupMembershipResourceModel{
		ID:      current.ID,
		Group:   current.Group,
		Mode:    current.Mode,
		Members: membersSet,
	}, false, diags
}

// settledMembershipsIntoModel reads the memberships after a write until three reads in a row
// show the planned members: replicas answer one at a time, so the read after the sync wait could
// still miss a member the wait had seen. Running out of time is not an error here: the last read
// is returned, and Terraform reports whatever still differs from the plan.
func (r *GroupMembershipResource) settledMembershipsIntoModel(ctx context.Context, plan groupMembershipResourceModel) (groupMembershipResourceModel, bool, diag.Diagnostics) {
	var last groupMembershipResourceModel
	var lastGone bool
	var lastDiags diag.Diagnostics
	_, err := retry.UntilValue(ctx, retry.Options{
		What:   fmt.Sprintf("the memberships of group [%s] to show the planned members", plan.Group.ValueString()),
		Stable: 3,
	}, func(ctx context.Context) (bool, bool, error) {
		last, lastGone, lastDiags = r.readMembershipsIntoModel(ctx, plan)
		if lastDiags.HasError() || lastGone {
			return true, true, nil // not a lag: report it as read
		}
		return true, last.Members.Equal(plan.Members), nil
	})
	if err != nil && !retry.IsTimeout(err) {
		lastDiags.AddError("Failed to read group memberships", err.Error())
	}
	return last, lastGone, lastDiags
}

// waitForMembershipSync polls ADO until the desired membership changes are reflected
// or the timeout is reached.
func (r *GroupMembershipResource) waitForMembershipSync(ctx context.Context, group string, toAdd, toRemove []string, continuousOccurrences int) error {
	toAddSet := toStringSet(toAdd)
	toRemoveSet := toStringSet(toRemove)

	err := retry.Until(ctx, retry.Options{
		What: fmt.Sprintf("memberships of group [%s] to sync", group),
		// The sync of an Entra ID (AAD) backed group can take many minutes; the 60 minutes were
		// inherited from the provider this one forked and kept.
		Timeout:  membershipSyncTimeout,
		Delay:    5 * time.Second,
		Interval: 5 * time.Second,
		Stable:   continuousOccurrences,
	}, func(context.Context) (bool, error) {
		actual, err := getGroupMemberships(ctx, r.client, group)
		if err != nil {
			return false, fmt.Errorf("reading group memberships: %+v", err)
		}
		actualSet := map[string]bool{}
		for _, m := range *actual {
			actualSet[*m.MemberDescriptor] = true
		}
		// If any member we want to ADD is not yet present, or any member we want to REMOVE
		// is still present, the memberships are not in sync yet.
		for mbr := range toAddSet {
			if !actualSet[mbr] {
				return false, nil
			}
		}
		for mbr := range toRemoveSet {
			if actualSet[mbr] {
				return false, nil
			}
		}
		return true, nil
	})
	if err != nil {
		return retry.Wrapf(err, "error waiting for DevOps synching memberships for group [%s]", group)
	}
	return nil
}

// membershipSyncTimeout bounds how long a membership write waits for the service to show it.
const membershipSyncTimeout = 60 * time.Minute
