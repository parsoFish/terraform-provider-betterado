package security

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &securityPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &securityPermissionsFrameworkResource{}
)

// securityPermissionsFrameworkResource is the terraform-plugin-framework
// implementation of betterado_security_permissions.
type securityPermissionsFrameworkResource struct {
	client *client.AggregatedClient

	// converge overrides the write-convergence settings (unit tests only).
	converge *securityPermissionsConverge
}

// NewSecurityPermissionsResource returns a new framework resource for
// betterado_security_permissions.
func NewSecurityPermissionsResource() resource.Resource {
	return &securityPermissionsFrameworkResource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type securityPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	NamespaceID          types.String   `tfsdk:"namespace_id"`
	Token                types.String   `tfsdk:"token"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_permissions"
}

func (r *securityPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages generic security ACL permissions in Azure DevOps via the Security REST API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, formed as `<namespace_id>/<token>/<principal>`.",
				PlanModifiers: []planmodifier.String{
					spUseStateForUnknownString(),
				},
			},
			"namespace_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the security namespace.",
				PlanModifiers: []planmodifier.String{
					spRequiresReplaceString(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"token": schema.StringAttribute{
				Required:    true,
				Description: "The security token for the resource.",
				PlanModifiers: []planmodifier.String{
					spRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The subject descriptor of the principal (user or group), as exported by the `subject_descriptor` attribute of the identity and group data sources. An identity ID is not accepted.",
				PlanModifiers: []planmodifier.String{
					spRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of permission names to values (`allow`, `deny` or `notset`; case-insensitive). On import, every permission the principal has allowed or denied on the token.",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive(securityPermissionAllow, securityPermissionDeny, securityPermissionNotSet),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     spStaticBool(true),
				Description: replaceplan.Description("this token"),
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the token inherits permissions from its parent (a property of the token's ACL, not of the principal; it is changed with `betterado_security_acl`).",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal effectively holds on the token, explicit and inherited together, as a map of permission name to `allow` or `deny`. A permission that is neither allowed nor denied is absent.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal inherits from the token's parents, as a map of permission name to `allow` or `deny`. A permission that is neither allowed nor denied is absent.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
				Delete: true,
			}),
		},
	}
}

// ── Provider data injection ───────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = c
}

// convergeSettings is the write-convergence setting with the operation timeout.
func (r *securityPermissionsFrameworkResource) convergeSettings(timeout time.Duration) securityPermissionsConverge {
	if r.converge != nil {
		return *r.converge
	}
	cfg := defaultSecurityPermissionsConverge
	cfg.timeout = timeout
	return cfg
}

// ── Create ────────────────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_permissions Create: provider client not configured")
		return
	}

	var model securityPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// This timeout is the length of the write-convergence wait, applied by the retry
	// helper under the request context. It is not a deadline on the whole operation:
	// that would end the wait with a context error instead of its "timed out" report.
	timeout, diags := model.Timeouts.Create(ctx, defaultSecurityPermissionsConverge.timeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyPermissions(ctx, &model, timeout); err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_permissions Read: provider client not configured")
		return
	}

	var model securityPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("invalid namespace_id: %v", err))
		return
	}

	token := model.Token.ValueString()
	principal := model.Principal.ValueString()

	// Resolve identity descriptor. Only a principal the service no longer knows
	// takes the resource out of state; any other failure is an error.
	identityDescriptor, err := resolveIdentityDescriptor(ctx, r.client, principal)
	if err != nil {
		if errors.Is(err, errSecurityIdentityNotFound) {
			log.Printf("[INFO] betterado_security_permissions Read: principal %s no longer exists, removing from state: %v", principal, err)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("resolving identity for principal '%s': %v", principal, err))
		return
	}

	// Get namespace actions for bit→name mapping.
	actions, err := r.getActionMap(ctx, namespaceID)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying namespace actions: %v", err))
		return
	}

	snap, err := r.readSnapshot(ctx, namespaceID, token, identityDescriptor)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying ACL: %v", err))
		return
	}

	// A resource being imported has no permissions in state yet: adopt the ACE.
	// There must be one to adopt.
	if model.Permissions.IsNull() {
		if !snap.Found {
			resp.State.RemoveResource(ctx)
			return
		}
		permMap, diags := types.MapValueFrom(ctx, types.StringType, securityPermissionsFromBits(snap.Allow, snap.Deny, actions))
		resp.Diagnostics.Append(diags...)
		model.Permissions = permMap
	} else {
		declared := map[string]string{}
		resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &declared, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		// No ACE reads as every declared permission being notset: a configuration
		// that is all notset has no ACE and must not be recreated on every plan.
		current, err := securityPermissionsDeclared(declared, snap, actions)
		if err != nil {
			resp.Diagnostics.AddError("Read error", err.Error())
			return
		}
		permMap, diags := types.MapValueFrom(ctx, types.StringType, current)
		resp.Diagnostics.Append(diags...)
		model.Permissions = permMap
	}
	resp.Diagnostics.Append(model.applySnapshot(ctx, snap, actions)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_permissions Update: provider client not configured")
		return
	}

	var model securityPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Merge in state for computed fields.
	var stateModel securityPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &stateModel)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsUnknown() || model.ID.IsNull() {
		model.ID = stateModel.ID
	}
	timeout, diags := model.Timeouts.Update(ctx, defaultSecurityPermissionsConverge.timeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyPermissions(ctx, &model, timeout); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Delete ────────────────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_permissions Delete: provider client not configured")
		return
	}

	var model securityPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Delete(ctx, defaultSecurityPermissionsConverge.timeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("invalid namespace_id: %v", err))
		return
	}

	token := model.Token.ValueString()
	principal := model.Principal.ValueString()

	// Resolve identity descriptor. A principal the service no longer knows has
	// no ACE left to remove; any other failure must not drop an existing ACE.
	identityDescriptor, err := resolveIdentityDescriptor(ctx, r.client, principal)
	if err != nil {
		if errors.Is(err, errSecurityIdentityNotFound) {
			log.Printf("[INFO] betterado_security_permissions Delete: principal %s no longer exists, nothing to remove: %v", principal, err)
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("resolving identity for principal '%s': %v", principal, err))
		return
	}

	actions, err := r.getActionMap(ctx, namespaceID)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("querying namespace actions: %v", err))
		return
	}

	// Get permissions map to determine managed bits.
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	managedBits := securityPermissionsManagedBits(configPerms, actions)

	snap, err := r.readSnapshot(ctx, namespaceID, token, identityDescriptor)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("querying current ACL: %v", err))
		return
	}
	if !snap.Found {
		log.Printf("[INFO] betterado_security_permissions Delete: ACE for principal %s not found", principal)
		return
	}

	newAllow := snap.Allow &^ managedBits
	newDeny := snap.Deny &^ managedBits

	// The service keeps an (empty) entry for a principal once one was written:
	// RemoveAccessControlEntries only zeroes the bits, and answers false for an
	// entry that is already empty, so clearing the managed bits is the removal.
	// Bits the resource does not manage are kept.
	if err = r.writeACE(ctx, namespaceID, token, identityDescriptor, newAllow, newDeny, false); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing managed permissions: %v", err))
		return
	}

	_, err = waitForSecurityPermissions(ctx, r.convergeSettings(timeout),
		fmt.Sprintf("the managed permissions of principal %s on token %s to be removed", principal, token),
		func(ctx context.Context) (securityPermissionsSnapshot, error) {
			return r.readSnapshot(ctx, namespaceID, token, identityDescriptor)
		},
		func(s securityPermissionsSnapshot) bool { return securityPermissionsManagedCleared(s, managedBits) })
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}

	log.Printf("[INFO] betterado_security_permissions Delete: successfully removed managed permissions for principal %s", principal)
}

// ── Import ────────────────────────────────────────────────────────────────────

func (r *securityPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	namespaceID, token, principal, err := parseSecurityPermissionsImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("namespace_id"), namespaceID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("token"), token)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	// The permissions are left null: Read adopts every allowed or denied
	// permission of the ACE. An imported resource has no timeouts until the
	// configuration adds them.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("timeouts"), securityPermissionsNullTimeouts())...)
}

// securityPermissionsNullTimeouts is the unset timeouts value.
func securityPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
		"delete": types.StringType,
	})}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// applySnapshot fills the computed attributes from a read of the ACE.
func (m *securityPermissionsModel) applySnapshot(ctx context.Context, snap securityPermissionsSnapshot, actions map[string]int) diag.Diagnostics {
	var diags diag.Diagnostics
	if snap.InheritPermissions != nil {
		m.InheritPermissions = types.BoolValue(*snap.InheritPermissions)
	} else {
		m.InheritPermissions = types.BoolNull()
	}
	effective, d := types.MapValueFrom(ctx, types.StringType, securityPermissionsFromBits(snap.EffectiveAllow, snap.EffectiveDeny, actions))
	diags.Append(d...)
	inherited, d := types.MapValueFrom(ctx, types.StringType, securityPermissionsFromBits(snap.InheritedAllow, snap.InheritedDeny, actions))
	diags.Append(d...)
	m.EffectivePermissions = effective
	m.InheritedPermissions = inherited
	return diags
}

// readSnapshot reads the principal's ACE (with extended information) on a token.
func (r *securityPermissionsFrameworkResource) readSnapshot(ctx context.Context, namespaceID uuid.UUID, token, descriptor string) (securityPermissionsSnapshot, error) {
	bTrue := true
	acls, err := r.client.SecurityClient.QueryAccessControlLists(ctx, security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
		Descriptors:         &descriptor,
		IncludeExtendedInfo: &bTrue,
	})
	if err != nil {
		return securityPermissionsSnapshot{}, err
	}
	return securityPermissionsSnapshotFromACLs(acls, token, descriptor), nil
}

// writeACE sets the allow and deny bits of a principal on a token.
func (r *securityPermissionsFrameworkResource) writeACE(ctx context.Context, namespaceID uuid.UUID, token, descriptor string, allow, deny int, merge bool) error {
	ace := security.AccessControlEntry{
		Descriptor: &descriptor,
		Allow:      &allow,
		Deny:       &deny,
		ExtendedInfo: &security.AceExtendedInformation{
			EffectiveAllow: &allow,
			EffectiveDeny:  &deny,
			InheritedAllow: new(int),
			InheritedDeny:  new(int),
		},
	}
	container := struct {
		Token                *string                        `json:"token,omitempty"`
		Merge                *bool                          `json:"merge,omitempty"`
		AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
	}{
		Token:                &token,
		Merge:                &merge,
		AccessControlEntries: &[]security.AccessControlEntry{ace},
	}
	_, err := r.client.SecurityClient.SetAccessControlEntries(ctx, security.SetAccessControlEntriesArgs{
		SecurityNamespaceId: &namespaceID,
		Container:           container,
	})
	return err
}

// getActionMap returns a map of action name → bit value for the given namespace.
func (r *securityPermissionsFrameworkResource) getActionMap(ctx context.Context, namespaceID uuid.UUID) (map[string]int, error) {
	namespaces, err := r.client.SecurityClient.QuerySecurityNamespaces(ctx, security.QuerySecurityNamespacesArgs{
		SecurityNamespaceId: &namespaceID,
	})
	if err != nil {
		return nil, fmt.Errorf("querying security namespace: %v", err)
	}
	if namespaces == nil || len(*namespaces) == 0 {
		return nil, fmt.Errorf("namespace %s not found", namespaceID.String())
	}

	ns := (*namespaces)[0]
	actionMap := make(map[string]int)
	if ns.Actions != nil {
		for _, action := range *ns.Actions {
			if action.Name != nil && action.Bit != nil {
				actionMap[*action.Name] = *action.Bit
			}
		}
	}
	return actionMap, nil
}

// applyPermissions writes the ACE, waits until the service serves it on several
// consecutive reads, and takes the computed attributes from that read.
func (r *securityPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *securityPermissionsModel, timeout time.Duration) error {
	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		return fmt.Errorf("invalid namespace_id: %v", err)
	}

	token := model.Token.ValueString()
	principal := model.Principal.ValueString()
	replace := model.Replace.ValueBool()

	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return fmt.Errorf("reading permissions from plan")
	}

	identityDescriptor, err := resolveIdentityDescriptor(ctx, r.client, principal)
	if err != nil {
		return fmt.Errorf("resolving identity for principal '%s': %v", principal, err)
	}

	actions, err := r.getActionMap(ctx, namespaceID)
	if err != nil {
		return err
	}

	allowBits, denyBits, err := securityPermissionsBits(configPerms, actions)
	if err != nil {
		return err
	}

	if err := r.writeACE(ctx, namespaceID, token, identityDescriptor, allowBits, denyBits, !replace); err != nil {
		return fmt.Errorf("setting permissions: %v", err)
	}

	snap, err := waitForSecurityPermissions(ctx, r.convergeSettings(timeout),
		fmt.Sprintf("the written permissions of principal %s on token %s to be served", principal, token),
		func(ctx context.Context) (securityPermissionsSnapshot, error) {
			s, readErr := r.readSnapshot(ctx, namespaceID, token, identityDescriptor)
			if readErr != nil {
				return s, fmt.Errorf("polling permissions: %v", readErr)
			}
			return s, nil
		},
		func(s securityPermissionsSnapshot) bool {
			return securityPermissionsMatchesWrite(s, allowBits, denyBits, replace)
		})
	if err != nil {
		return err
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", namespaceID.String(), token, principal))
	if diags := model.applySnapshot(ctx, snap, actions); diags.HasError() {
		return fmt.Errorf("building the computed attributes: %v", diags)
	}
	return nil
}
