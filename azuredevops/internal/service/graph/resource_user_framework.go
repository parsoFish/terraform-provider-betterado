package graph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

var (
	_ resource.Resource                     = (*userResource)(nil)
	_ resource.ResourceWithConfigure        = (*userResource)(nil)
	_ resource.ResourceWithConfigValidators = (*userResource)(nil)
	_ resource.ResourceWithImportState      = (*userResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*userResource)(nil)
)

// userResource is the terraform-plugin-framework implementation of betterado_user:
// a Graph user materialised in the organisation from an identity that already
// exists in its origin (Entra ID, or a Microsoft account).
type userResource struct {
	client *client.AggregatedClient
}

// NewUserResource returns a new resource.Resource for betterado_user.
func NewUserResource() resource.Resource {
	return &userResource{}
}

// userResourceModel maps the schema data to Go types.
type userResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Descriptor    types.String `tfsdk:"descriptor"`
	MailAddress   types.String `tfsdk:"mail_address"`
	PrincipalName types.String `tfsdk:"principal_name"`
	OriginID      types.String `tfsdk:"origin_id"`
	Origin        types.String `tfsdk:"origin"`
	UserID        types.String `tfsdk:"user_id"`
	MemberOf      types.Set    `tfsdk:"member_of"`
	UpdateMapping types.Object `tfsdk:"update_mapping"`
	DisplayName   types.String `tfsdk:"display_name"`
	Domain        types.String `tfsdk:"domain"`
	SubjectKind   types.String `tfsdk:"subject_kind"`
}

// userUpdateMappingAttrTypes is the object type of update_mapping.
var userUpdateMappingAttrTypes = map[string]attr.Type{
	"origin_id":      types.StringType,
	"principal_name": types.StringType,
}

func (r *userResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	stringInput := func(desc string, extra ...schemavalidator.String) schema.StringAttribute {
		return schema.StringAttribute{
			Optional: true,
			Computed: true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
				groupRequiresReplace(),
			},
			Validators:  append([]schemavalidator.String{stringvalidator.LengthAtLeast(1)}, extra...),
			Description: desc,
		}
	}
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Computed:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			Description:   desc,
		}
	}

	resp.Schema = schema.Schema{
		Description: "Manages a user of the organisation: an identity that already exists in Entra ID or as a Microsoft " +
			"account is added to the organisation through the Graph API, and removed from it on destroy. Exactly one of " +
			"mail_address, principal_name and origin_id says which identity. This adds a person to the organisation; it " +
			"assigns no licence (see betterado_user_entitlement for that).",
		Attributes: map[string]schema.Attribute{
			"id":         computed("The descriptor of the user."),
			"descriptor": computed("The descriptor of the user, the primary way to reference it."),
			"mail_address": stringInput("The mail address of the identity to add, looked up in its origin. " +
				"Conflicts with principal_name and origin_id. Changing it replaces the user."),
			"principal_name": stringInput("The principal name (UPN) of the identity to add, looked up in its origin. " +
				"Conflicts with mail_address and origin_id. Changing it replaces the user."),
			"origin_id": stringInput("The object id (or SID) of the identity to add in its origin. Conflicts with " +
				"mail_address and principal_name. Changing it replaces the user."),
			"origin": stringInput("The origin of the identity (for example aad), which origin_id is looked up in. " +
				"Only with origin_id; read back from the service otherwise. Changing it replaces the user."),
			"user_id": stringInput("The storage key (UUID) of the user. When set, the user is created with this storage "+
				"key; changing it replaces the user.", uuidString()),
			"member_of": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "A set of descriptors of groups the user is a direct member of. The user joins them when it is " +
					"created and the set is reconciled on update. Only the listed groups are managed: memberships the service " +
					"adds on its own and memberships managed by betterado_group_membership are left alone, and a user is not " +
					"imported with a member_of.",
			},
			"update_mapping": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Maps the existing user to a different identity in its origin, for example after a tenant switch: " +
					"the user keeps its descriptor and its permissions. Set exactly one of its attributes. It applies to a user " +
					"that already exists, so add it in a later apply and remove the mail_address, principal_name, origin_id and " +
					"origin you created the user with; they then read back the new identity. The service is not asked to undo a " +
					"mapping when it is removed from the configuration.",
				Attributes: map[string]schema.Attribute{
					"origin_id": schema.StringAttribute{
						Optional:    true,
						Description: "The object id (or SID) of the identity to map the user to.",
						Validators: []schemavalidator.String{
							stringvalidator.LengthAtLeast(1),
							stringvalidator.ExactlyOneOf(path.MatchRelative().AtParent().AtName("principal_name")),
						},
					},
					"principal_name": schema.StringAttribute{
						Optional:    true,
						Description: "The principal name (UPN) of the identity to map the user to.",
						Validators:  []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
					},
				},
			},
			"display_name": computed("The display name of the user."),
			"domain":       computed("The domain the user belongs to."),
			"subject_kind": computed("The subject kind of the user."),
		},
	}
}

// ConfigValidators enforces that one identity is named: the three create modes
// conflict with each other, origin goes with origin_id only, and update_mapping
// replaces the create-mode attributes.
func (r *userResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	root := path.MatchRoot
	validators := []resource.ConfigValidator{
		resourcevalidator.Conflicting(root("mail_address"), root("principal_name"), root("origin_id")),
		resourcevalidator.Conflicting(root("origin"), root("mail_address")),
		resourcevalidator.Conflicting(root("origin"), root("principal_name")),
	}
	for _, input := range []string{"mail_address", "principal_name", "origin_id", "origin"} {
		validators = append(validators, resourcevalidator.Conflicting(root("update_mapping"), root(input)))
	}
	return validators
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = c
}

// ModifyPlan marks the attributes a mapping changes as unknown: the service
// decides what the user reads back as once it is mapped to another identity.
func (r *userResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.UpdateMapping.IsNull() || plan.UpdateMapping.Equal(state.UpdateMapping) {
		return
	}
	for _, name := range []string{"mail_address", "principal_name", "origin_id", "origin", "display_name", "domain"} {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), types.StringUnknown())...)
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	storageKey, diags := userStorageKeyFromPlan(plan)
	resp.Diagnostics.Append(diags...)
	parents, diags := userMemberOfFromPlan(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.createUser(plan, storageKey, parents)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create user", err.Error())
		return
	}

	// The write's own response is the state; a read straight after the write is
	// served by a replica that may not have the user yet.
	state := userModelFromAPI(created, plan)
	state.MemberOf = plan.MemberOf
	state.UserID = plan.UserID

	if plan.UserID.IsUnknown() || plan.UserID.IsNull() {
		key, err := r.storageKey(ctx, *created.Descriptor, true)
		state.UserID = types.StringPointerValue(key)
		if err != nil {
			// The user exists: keep it in state (tainted) so it is not orphaned.
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			resp.Diagnostics.AddError("Failed to read the storage key of the new user", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// createUser calls the create operation for the identity the plan names.
func (r *userResource) createUser(plan userResourceModel, storageKey *uuid.UUID, parents *[]string) (*graph.GraphUser, error) {
	var (
		user *graph.GraphUser
		err  error
	)
	switch {
	case knownString(plan.MailAddress) != nil:
		user, err = r.client.GraphClient.CreateUserMailAddress(r.client.Ctx, graph.CreateUserMailAddressArgs{
			CreationContext: &graph.GraphUserMailAddressCreationContext{
				StorageKey:  storageKey,
				MailAddress: knownString(plan.MailAddress),
			},
			GroupDescriptors: parents,
		})
	case knownString(plan.PrincipalName) != nil:
		user, err = r.client.GraphClient.CreateUserUserPrincipalName(r.client.Ctx, graph.CreateUserUserPrincipalNameArgs{
			CreationContext: &graph.GraphUserPrincipalNameCreationContext{
				StorageKey:    storageKey,
				PrincipalName: knownString(plan.PrincipalName),
			},
			GroupDescriptors: parents,
		})
	case knownString(plan.OriginID) != nil:
		user, err = r.client.GraphClient.CreateUserOriginId(r.client.Ctx, graph.CreateUserOriginIdArgs{
			CreationContext: &graph.GraphUserOriginIdCreationContext{
				StorageKey: storageKey,
				Origin:     knownString(plan.Origin),
				OriginId:   knownString(plan.OriginID),
			},
			GroupDescriptors: parents,
		})
	default:
		return nil, fmt.Errorf("one of mail_address, principal_name or origin_id must be set to say which identity to add")
	}
	if err != nil {
		return nil, err
	}
	if user == nil || user.Descriptor == nil || *user.Descriptor == "" {
		return nil, fmt.Errorf("the service accepted the request but returned no user descriptor")
	}
	return user, nil
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	descriptor := state.ID.ValueString()

	user, err := r.client.GraphClient.GetUser(r.client.Ctx, graph.GetUserArgs{UserDescriptor: converter.String(descriptor)})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read user", err.Error())
		return
	}
	if user == nil || user.Descriptor == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	next := userModelFromAPI(user, state)
	key, err := r.storageKey(ctx, descriptor, false)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read the storage key of the user", err.Error())
		return
	}
	next.UserID = userKeepCase(state.UserID, key)

	parents, err := groupReadParents(descriptor, r.client)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read the group memberships of the user", err.Error())
		return
	}
	memberOf, diags := managedParents(state.MemberOf, parents)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	next.MemberOf = memberOf
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	descriptor := state.ID.ValueString()

	next := plan
	// Nothing but the mapping and member_of is updatable in place: the rest of
	// the plan is the prior state, or a replacement.
	next.ID, next.Descriptor, next.UserID = state.ID, state.Descriptor, state.UserID

	if !plan.UpdateMapping.IsNull() && !plan.UpdateMapping.Equal(state.UpdateMapping) {
		mapped, err := r.mapUser(descriptor, plan.UpdateMapping)
		if err != nil {
			resp.Diagnostics.AddError("Failed to map the user to another identity", err.Error())
			return
		}
		next = userModelFromAPI(mapped, plan)
		next.ID, next.Descriptor, next.UserID = state.ID, state.Descriptor, state.UserID
		next.MemberOf, next.UpdateMapping = plan.MemberOf, plan.UpdateMapping
	}

	if !plan.MemberOf.Equal(state.MemberOf) {
		if err := userReconcileMemberOf(ctx, r.client, descriptor, plan.MemberOf, state.MemberOf); err != nil {
			// The mapping may already have been applied: keep what is known in state.
			partial := next
			partial.MemberOf = state.MemberOf
			resp.Diagnostics.Append(resp.State.Set(ctx, partial)...)
			resp.Diagnostics.AddError("Failed to update member_of", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

// mapUser maps the user to the identity update_mapping names and returns the
// user the service answers with.
func (r *userResource) mapUser(descriptor string, mapping types.Object) (*graph.GraphUser, error) {
	attrs := mapping.Attributes()
	originID, _ := attrs["origin_id"].(types.String)
	principalName, _ := attrs["principal_name"].(types.String)

	var updateContext interface{}
	switch {
	case knownString(originID) != nil:
		updateContext = &graph.GraphUserOriginIdUpdateContext{OriginId: knownString(originID)}
	case knownString(principalName) != nil:
		updateContext = &graph.GraphUserPrincipalNameUpdateContext{PrincipalName: knownString(principalName)}
	default:
		return nil, fmt.Errorf("update_mapping must set origin_id or principal_name")
	}
	user, err := r.client.GraphClient.UpdateUser(r.client.Ctx, graph.UpdateUserArgs{
		UserDescriptor: converter.String(descriptor),
		UpdateContext:  updateContext,
	})
	if err != nil {
		return nil, err
	}
	if user == nil || user.Descriptor == nil {
		return nil, fmt.Errorf("the service accepted the mapping but returned no user")
	}
	return user, nil
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.GraphClient.DeleteUser(r.client.Ctx, graph.DeleteUserArgs{
		UserDescriptor: converter.String(state.ID.ValueString()),
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete user", err.Error())
	}
}

// ImportState adopts an existing user; the import id is the user descriptor.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
