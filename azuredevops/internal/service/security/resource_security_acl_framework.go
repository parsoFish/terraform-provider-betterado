package security

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &securityACLResource{}
	_ resource.ResourceWithConfigure   = &securityACLResource{}
	_ resource.ResourceWithImportState = &securityACLResource{}

	// The service is eventually consistent after an ACL write: the resource polls
	// the read until it reflects the write. Variables so the unit tests can shorten them.
	securityACLPollTimeout                = 3 * time.Minute
	securityACLPollInterval time.Duration // zero: the retry package's default
	// Reads are served by replicas that do not all see a write at the same time:
	// a read that matches is followed by another before the write is trusted.
	securityACLConfirmations = 2
)

// securityACLResource is the terraform-plugin-framework implementation of
// betterado_security_acl: the whole access control list of one token.
type securityACLResource struct {
	client *client.AggregatedClient
}

// NewSecurityACLResource returns a new framework resource for betterado_security_acl.
func NewSecurityACLResource() resource.Resource {
	return &securityACLResource{}
}

type securityACLModel struct {
	ID                 types.String `tfsdk:"id"`
	NamespaceID        types.String `tfsdk:"namespace_id"`
	Token              types.String `tfsdk:"token"`
	InheritPermissions types.Bool   `tfsdk:"inherit_permissions"`
	ACEs               types.Set    `tfsdk:"aces"`
}

type securityACLEntryModel struct {
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
}

var securityACLEntryAttrTypes = map[string]attr.Type{
	"principal":   types.StringType,
	"permissions": types.MapType{ElemType: types.StringType},
}

// securityACLSnapshot is an ACL as the service holds it: ACEs keyed by identity descriptor.
type securityACLSnapshot struct {
	Inherit bool
	ACEs    map[string][2]int // allow, deny
}

func (r *securityACLResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_acl"
}

func (r *securityACLResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the whole access control list (ACL) of one token in a security namespace: whether the token inherits permissions and the complete set of access control entries. The resource is authoritative: creating it overwrites the token's existing ACL and destroying it removes the ACL (without its child tokens). To manage a single principal's entry without touching the others use `betterado_security_permissions`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Formed as `<namespace_id>/<token>`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"namespace_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the security namespace.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"token": schema.StringAttribute{
				Required:    true,
				Description: "The security token the ACL belongs to.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[^,]*$`), "must not contain a comma"),
				},
			},
			"inherit_permissions": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the token inherits permissions from its parent token. Defaults to `true`.",
			},
			"aces": schema.SetNestedAttribute{
				Optional:    true,
				Description: "The complete set of access control entries of the token. Entries of other principals are removed.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"principal": schema.StringAttribute{
							Required:    true,
							Description: "The subject descriptor of the user or group.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"permissions": schema.MapAttribute{
							Required:    true,
							ElementType: types.StringType,
							Description: "Map of permission names to `allow` or `deny`. A permission that is not listed is not set.",
							Validators: []validator.Map{
								mapvalidator.SizeAtLeast(1),
								mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
								mapvalidator.ValueStringsAre(stringvalidator.OneOf(securityACLAllow, securityACLDeny)),
							},
						},
					},
				},
			},
		},
	}
}

func (r *securityACLResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// entries reads the planned or stored ACEs.
func securityACLEntries(ctx context.Context, set types.Set) ([]securityACLEntryModel, diag.Diagnostics) {
	var out []securityACLEntryModel
	if set.IsNull() || set.IsUnknown() {
		return out, nil
	}
	return out, set.ElementsAs(ctx, &out, false)
}

// desired turns the plan into the ACL to write: identity descriptor -> bits.
func (r *securityACLResource) desired(ctx context.Context, model securityACLModel, namespaceID uuid.UUID) (securityACLSnapshot, error) {
	snap := securityACLSnapshot{Inherit: model.InheritPermissions.ValueBool(), ACEs: map[string][2]int{}}
	entries, diags := securityACLEntries(ctx, model.ACEs)
	if diags.HasError() {
		return snap, fmt.Errorf("reading aces from the plan: %v", diags)
	}
	if len(entries) == 0 {
		return snap, nil
	}
	actions, err := securityACLActionMap(ctx, r.client, namespaceID)
	if err != nil {
		return snap, err
	}
	for _, e := range entries {
		principal := e.Principal.ValueString()
		perms := map[string]string{}
		if d := e.Permissions.ElementsAs(ctx, &perms, false); d.HasError() {
			return snap, fmt.Errorf("reading the permissions of %q: %v", principal, d)
		}
		allow, deny, err := securityACLBits(actions, perms)
		if err != nil {
			return snap, fmt.Errorf("principal %q: %w", principal, err)
		}
		descriptor, err := resolveIdentityDescriptor(ctx, r.client, principal)
		if err != nil {
			return snap, fmt.Errorf("resolving principal %q: %w", principal, err)
		}
		if _, dup := snap.ACEs[descriptor]; dup {
			return snap, fmt.Errorf("principal %q appears more than once in aces", principal)
		}
		snap.ACEs[descriptor] = [2]int{allow, deny}
	}
	return snap, nil
}

// fetch reads the ACL of the token; found is false when the token has none.
func (r *securityACLResource) fetch(ctx context.Context, namespaceID uuid.UUID, token string) (securityACLSnapshot, bool, error) {
	acls, err := r.client.SecurityClient.QueryAccessControlLists(ctx, security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Token:               &token,
	})
	if err != nil {
		return securityACLSnapshot{}, false, fmt.Errorf("querying the ACL: %w", err)
	}
	if acls == nil {
		return securityACLSnapshot{}, false, nil
	}
	for _, acl := range *acls {
		if acl.Token == nil || !strings.EqualFold(*acl.Token, token) {
			continue
		}
		snap := securityACLSnapshot{Inherit: true, ACEs: map[string][2]int{}}
		if acl.InheritPermissions != nil {
			snap.Inherit = *acl.InheritPermissions
		}
		if acl.AcesDictionary != nil {
			for descriptor, ace := range *acl.AcesDictionary {
				snap.ACEs[descriptor] = [2]int{securityACLInt(ace.Allow), securityACLInt(ace.Deny)}
			}
		}
		return snap, true, nil
	}
	return securityACLSnapshot{}, false, nil
}

func securityACLEqual(a, b securityACLSnapshot) bool {
	if a.Inherit != b.Inherit || len(a.ACEs) != len(b.ACEs) {
		return false
	}
	for d, bits := range a.ACEs {
		if other, ok := b.ACEs[d]; !ok || other != bits {
			return false
		}
	}
	return true
}

// securityACLEmpty reports the state a removed ACL reads back as: none, or
// inheriting with no entries.
func securityACLEmpty(s securityACLSnapshot, found bool) bool {
	return !found || (s.Inherit && len(s.ACEs) == 0)
}

// wait polls fetch until done accepts the result, a clear error on timeout.
func (r *securityACLResource) wait(ctx context.Context, namespaceID uuid.UUID, token, what string, done func(securityACLSnapshot, bool) bool) error {
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the ACL of token %q to %s", token, what),
		Timeout:  securityACLPollTimeout,
		Interval: securityACLPollInterval,
		Stable:   securityACLConfirmations,
	}, func(context.Context) (bool, error) {
		snap, found, err := r.fetch(ctx, namespaceID, token)
		if err != nil {
			return false, fmt.Errorf("polling the ACL: %w", err)
		}
		return done(snap, found), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the ACL of token %q did not %s within %s", token, what, t.Timeout)
	})
}

func (r *securityACLResource) write(ctx context.Context, op string, plan securityACLModel, diags *diag.Diagnostics) (securityACLModel, bool) {
	if r.client == nil {
		diags.AddError("Client not configured", "betterado_security_acl "+op+": provider client not configured")
		return plan, false
	}
	namespaceID, err := uuid.Parse(plan.NamespaceID.ValueString())
	if err != nil {
		diags.AddError(op+" error", fmt.Sprintf("invalid namespace_id: %v", err))
		return plan, false
	}
	token := plan.Token.ValueString()
	want, err := r.desired(ctx, plan, namespaceID)
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return plan, false
	}

	aces := map[string]security.AccessControlEntry{}
	for descriptor, bits := range want.ACEs {
		allow, deny, d := bits[0], bits[1], descriptor
		aces[descriptor] = security.AccessControlEntry{Descriptor: &d, Allow: &allow, Deny: &deny}
	}
	inherit := want.Inherit
	count := 1
	err = r.client.SecurityClient.SetAccessControlLists(ctx, security.SetAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		AccessControlLists: &azuredevops.VssJsonCollectionWrapper{
			Count: &count,
			Value: &[]interface{}{security.AccessControlList{
				Token:              &token,
				InheritPermissions: &inherit,
				AcesDictionary:     &aces,
			}},
		},
	})
	if err != nil {
		diags.AddError(op+" error", fmt.Sprintf("setting the ACL: %v", err))
		return plan, false
	}
	err = r.wait(ctx, namespaceID, token, "read back as written", func(s securityACLSnapshot, found bool) bool {
		return found && securityACLEqual(s, want)
	})
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return plan, false
	}
	plan.ID = types.StringValue(namespaceID.String() + "/" + token)
	return plan, true
}

func (r *securityACLResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan securityACLModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state, ok := r.write(ctx, "Create", plan, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *securityACLResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan securityACLModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state, ok := r.write(ctx, "Update", plan, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *securityACLResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_acl Read: provider client not configured")
		return
	}
	var model securityACLModel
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
	snap, found, err := r.fetch(ctx, namespaceID, token)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if !found {
		log.Printf("[INFO] betterado_security_acl: no ACL for token %q; removing from state", token)
		resp.State.RemoveResource(ctx)
		return
	}
	actions, err := securityACLActionMap(ctx, r.client, namespaceID)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	descriptors := make([]string, 0, len(snap.ACEs))
	for d := range snap.ACEs {
		descriptors = append(descriptors, d)
	}
	subjects, err := securityACLSubjectsByDescriptor(ctx, r.client, descriptors)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	entries := make([]securityACLEntryModel, 0, len(snap.ACEs))
	for descriptor, bits := range snap.ACEs {
		perms, d := types.MapValueFrom(ctx, types.StringType, securityACLExplicit(actions, bits[0], bits[1]))
		resp.Diagnostics.Append(d...)
		entries = append(entries, securityACLEntryModel{Principal: types.StringValue(subjects[descriptor]), Permissions: perms})
	}
	if resp.Diagnostics.HasError() {
		return
	}
	model.InheritPermissions = types.BoolValue(snap.Inherit)
	// A token without entries stays null when the configuration left aces unset.
	if len(entries) > 0 || !model.ACEs.IsNull() {
		set, d := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: securityACLEntryAttrTypes}, entries)
		resp.Diagnostics.Append(d...)
		model.ACEs = set
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *securityACLResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_acl Delete: provider client not configured")
		return
	}
	var model securityACLModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("invalid namespace_id: %v", err))
		return
	}
	token := model.Token.ValueString()
	if _, found, err := r.fetch(ctx, namespaceID, token); err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	} else if !found {
		return
	}
	recurse := false
	removed, err := r.client.SecurityClient.RemoveAccessControlLists(ctx, security.RemoveAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		Tokens:              &token,
		Recurse:             &recurse,
	})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing the ACL: %v", err))
		return
	}
	if removed != nil && !*removed {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("the service did not remove the ACL of token %q", token))
		return
	}
	if err := r.wait(ctx, namespaceID, token, "be removed", securityACLEmpty); err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
	}
}

// ImportState accepts `<namespace_id>/<token>`, the resource id.
func (r *securityACLResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idx := strings.Index(req.ID, "/")
	if idx <= 0 || idx == len(req.ID)-1 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected `<namespace_id>/<token>`, got %q", req.ID))
		return
	}
	namespace, token := req.ID[:idx], req.ID[idx+1:]
	if _, err := uuid.Parse(namespace); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the namespace id %q is not a UUID: %v", namespace, err))
		return
	}
	if strings.Contains(token, ",") {
		resp.Diagnostics.AddError("Invalid import ID", "a token must not contain a comma")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("namespace_id"), namespace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("token"), token)...)
}
