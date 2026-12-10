package permissions

// scoped_permissions_resource.go is the resource shell shared by the typed
// permission resources whose token is built from a few scope attributes
// (betterado_environment_permissions, betterado_agent_pool_permissions). Each supplies a scopedPermissionsSpec.

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// scopedPermissionsSpec describes one typed permissions resource.
type scopedPermissionsSpec struct {
	// TypeSuffix is the resource name after the provider prefix.
	TypeSuffix  string
	Description string
	Namespace   securityhelper.SecurityNamespaceID
	// ScopeAttributes are the attributes that select the token. They are
	// strings; the spec marks them Required/Optional and ForceNew itself.
	ScopeAttributes map[string]schema.Attribute
	// ScopeNames lists the keys of ScopeAttributes (stable order).
	ScopeNames []string
	// Validators are the resource-level config validators.
	Validators []resource.ConfigValidator
	// Token builds the security token from the scope values ("" for null).
	Token func(scope map[string]string) (string, error)
	// ParseToken is the inverse of Token, used by import.
	ParseToken func(token string) (map[string]string, error)
	// ImportExample is a sample import id for the error message.
	ImportExample string

	// The fields below are for a type whose service behaves differently from the default engine in
	// scoped_permissions_engine.go; each is optional and the default is the engine's behaviour.

	// Shared replaces the shared attributes ("id", "principal", "permissions", "replace") a type words
	// or validates differently.
	Shared map[string]schema.Attribute
	// PollInterval and PollTimeout are the timings Apply and Clear are given; zero lets them use their own.
	PollInterval, PollTimeout time.Duration
	// Exists reports whether the object the token hangs on exists; Create refuses to write when it does
	// not (with Missing), Read removes the resource.
	Exists  func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (bool, error)
	Missing func(scope map[string]string) string
	// Apply writes the planned permissions and waits until the service reports them.
	Apply func(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, planned map[string]string, replace bool, timing scopedPermissionsTiming) error
	// ReadBack returns the permissions state holds for the principal on the token. declared is nil when
	// state does not name any (a Read straight after an import); found is false when the resource is gone.
	ReadBack func(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) (current map[string]string, found bool, err error)
	// Clear sets the declared permissions back to "notset".
	Clear func(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string, timing scopedPermissionsTiming) error
	// ParseImport splits an import ID into its scope values, its principal and the id to put in state;
	// nil means "<token>/<principal>" parsed with ParseToken, the id being the import ID.
	ParseImport func(importID string) (scopedPermissionsImport, error)
}

// scopedPermissionsTiming is how long and how often Apply and Clear poll.
type scopedPermissionsTiming struct {
	Interval, Timeout time.Duration
}

// scopedPermissionsImport is a parsed import ID of a type that has its own.
type scopedPermissionsImport struct {
	Scope     map[string]string
	Principal string
	// ID is the id to put in state.
	ID string
}

var (
	scopedPermissionsNonBlank = regexp.MustCompile(`\S`)
	scopedPermissionsNoSlash  = regexp.MustCompile(`^[^/]*$`)
)

type scopedPermissionsResource struct {
	spec   scopedPermissionsSpec
	client *client.AggregatedClient
	// pollInterval and pollTimeout, when set, override the spec's timings (the unit tests shorten them).
	pollInterval, pollTimeout time.Duration
}

var (
	_ resource.Resource                     = &scopedPermissionsResource{}
	_ resource.ResourceWithConfigure        = &scopedPermissionsResource{}
	_ resource.ResourceWithImportState      = &scopedPermissionsResource{}
	_ resource.ResourceWithConfigValidators = &scopedPermissionsResource{}
)

// scopedPermissionsAttrGetter is satisfied by tfsdk.Plan, State and Config.
type scopedPermissionsAttrGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

// scopedPermissionsValues are the attribute values every typed resource carries.
type scopedPermissionsValues struct {
	Principal   string
	Permissions map[string]string
	Replace     bool
	Scope       map[string]string
}

func (r *scopedPermissionsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.TypeSuffix
}

func (r *scopedPermissionsResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		// The wait for a write to read back; it defaults to the timing of the type's service.
		"timeouts": timeouts.Attributes(ctx, timeouts.Opts{Create: true, Update: true}),
		"id": schema.StringAttribute{
			Computed:    true,
			Description: aclPermissionsIDDescription,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"principal": schema.StringAttribute{
			Required:    true,
			Description: "The subject descriptor of the user or group the permissions are set for.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
			Validators: []validator.String{
				stringvalidator.RegexMatches(scopedPermissionsNonBlank, "must not be empty or consist entirely of whitespace"),
				stringvalidator.RegexMatches(scopedPermissionsNoSlash, "must not contain a slash"),
			},
		},
		"permissions": schema.MapAttribute{
			Required:    true,
			ElementType: types.StringType,
			Description: "Map of permission names to `allow`, `deny` or `notset`.",
			Validators: []validator.Map{
				mapvalidator.SizeAtLeast(1),
				mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
				mapvalidator.ValueStringsAre(stringvalidator.OneOf("allow", "deny", "notset")),
			},
		},
		"replace": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(true),
			Description: permissionsReplaceDescription("this token"),
		},
	}
	for name, a := range r.spec.Shared {
		attrs[name] = a
	}
	for name, a := range r.spec.ScopeAttributes {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{Description: r.spec.Description, Attributes: attrs}
}

func (r *scopedPermissionsResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return r.spec.Validators
}

func (r *scopedPermissionsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// values reads the shared and scope attributes from a plan or state.
func (r *scopedPermissionsResource) values(ctx context.Context, g scopedPermissionsAttrGetter) (scopedPermissionsValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	v := scopedPermissionsValues{Scope: map[string]string{}}
	var principal types.String
	var perms types.Map
	var replace types.Bool
	diags.Append(g.GetAttribute(ctx, path.Root("principal"), &principal)...)
	diags.Append(g.GetAttribute(ctx, path.Root("permissions"), &perms)...)
	diags.Append(g.GetAttribute(ctx, path.Root("replace"), &replace)...)
	if diags.HasError() {
		return v, diags
	}
	v.Principal = principal.ValueString()
	v.Replace = replace.ValueBool()
	if !perms.IsNull() && !perms.IsUnknown() {
		diags.Append(perms.ElementsAs(ctx, &v.Permissions, false)...)
	}
	for _, name := range r.spec.ScopeNames {
		var s types.String
		diags.Append(g.GetAttribute(ctx, path.Root(name), &s)...)
		v.Scope[name] = s.ValueString()
	}
	return v, diags
}

func (r *scopedPermissionsResource) target(v scopedPermissionsValues) (scopedPermissionsTarget, string, error) {
	token, err := r.spec.Token(v.Scope)
	if err != nil {
		return scopedPermissionsTarget{}, "", err
	}
	return scopedPermissionsTarget{Namespace: r.spec.Namespace, Token: token, Principal: v.Principal}, token, nil
}

// namespace opens the namespace on the token of the scope values.
func (r *scopedPermissionsResource) namespace(ctx context.Context, v scopedPermissionsValues) (*securityhelper.SecurityNamespace, string, error) {
	t, token, err := r.target(v)
	if err != nil {
		return nil, "", err
	}
	sn, err := t.namespace(ctx, r.client)
	if err != nil {
		return nil, "", err
	}
	return sn.WithContext(ctx), token, nil
}

// timing is the poll timing Apply and Clear are given: the resource's when set, else the spec's.
func (r *scopedPermissionsResource) timing() scopedPermissionsTiming {
	t := scopedPermissionsTiming{Interval: r.spec.PollInterval, Timeout: r.spec.PollTimeout}
	if t.Timeout <= 0 {
		t.Timeout = scopedPermissionsPollTimeout
	}
	if r.pollInterval > 0 {
		t.Interval = r.pollInterval
	}
	if r.pollTimeout > 0 {
		t.Timeout = r.pollTimeout
	}
	return t
}

func (r *scopedPermissionsResource) notConfigured(diags *diag.Diagnostics, op string) bool {
	if r.client == nil {
		diags.AddError("Client not configured", fmt.Sprintf("betterado_%s %s: provider client not configured", r.spec.TypeSuffix, op))
		return true
	}
	return false
}

func (r *scopedPermissionsResource) write(ctx context.Context, op string, plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	if r.notConfigured(diags, op) {
		return
	}
	v, d := r.values(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if op == "Create" && r.spec.Exists != nil {
		exists, err := r.spec.Exists(ctx, r.client, v.Scope)
		if err != nil {
			diags.AddError(op+" error", err.Error())
			return
		}
		if !exists {
			diags.AddError(op+" error", r.spec.Missing(v.Scope))
			return
		}
	}
	sn, token, err := r.namespace(ctx, v)
	if err != nil {
		diags.AddError(op+" error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}
	timing := r.timing()
	var planned timeouts.Value
	diags.Append(plan.GetAttribute(ctx, path.Root("timeouts"), &planned)...)
	// This timeout is the length of the write-convergence wait, applied by the retry
	// helper under the request context. It is not a deadline on the whole operation:
	// that would end the wait with a context error instead of its "timed out" report.
	var timeout time.Duration
	if op == "Create" {
		timeout, d = planned.Create(ctx, timing.Timeout)
	} else {
		timeout, d = planned.Update(ctx, timing.Timeout)
	}
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	timing.Timeout = timeout
	if r.spec.Apply != nil {
		err = r.spec.Apply(ctx, sn, v.Principal, v.Permissions, v.Replace, timing)
	} else {
		err = scopedPermissionsApply(ctx, sn, v.Principal, v.Permissions, v.Replace, v.Replace, timing.Timeout)
	}
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return
	}
	state.Raw = plan.Raw
	diags.Append(state.SetAttribute(ctx, path.Root("id"), token+"/"+v.Principal)...)
}

func (r *scopedPermissionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.write(ctx, "Create", req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *scopedPermissionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.write(ctx, "Update", req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *scopedPermissionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.notConfigured(&resp.Diagnostics, "Read") {
		return
	}
	v, d := r.values(ctx, req.State)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.spec.Exists != nil {
		exists, err := r.spec.Exists(ctx, r.client, v.Scope)
		if err != nil {
			resp.Diagnostics.AddError("Read error", err.Error())
			return
		}
		if !exists {
			resp.State.RemoveResource(ctx)
			return
		}
	}
	sn, _, err := r.namespace(ctx, v)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	known, err := sn.PrincipalKnown(v.Principal)
	if aclPermissionsNotFound(err) || (err == nil && !known) {
		log.Printf("[INFO] betterado_%s: the service knows no active identity for principal %q; removing from state", r.spec.TypeSuffix, v.Principal)
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	readBack := scopedPermissionsRead
	if r.spec.ReadBack != nil {
		readBack = r.spec.ReadBack
	}
	current, found, err := readBack(sn, v.Principal, v.Permissions)
	if aclPermissionsNotFound(err) {
		log.Printf("[INFO] betterado_%s: the entry of principal %q is gone; removing from state", r.spec.TypeSuffix, v.Principal)
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if !found && len(v.Permissions) > 0 && aclPermissionsAllNotSet(v.Permissions) {
		// A resource that manages only "notset" is satisfied by a token with no ACL.
		current, found = make(map[string]string, len(v.Permissions)), true
		for action := range v.Permissions {
			current[action] = string(securityhelper.PermissionTypeValues.NotSet)
		}
	}
	if !found {
		log.Printf("[INFO] betterado_%s: ACL for token %q not found; removing from state", r.spec.TypeSuffix, sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	permMap, diags := types.MapValueFrom(ctx, types.StringType, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("permissions"), permMap)...)
}

func (r *scopedPermissionsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.notConfigured(&resp.Diagnostics, "Delete") {
		return
	}
	v, d := r.values(ctx, req.State)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, _, err := r.namespace(ctx, v)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	// Nothing is written for a principal the service does not know or a token that has no ACL: there is no entry to clear.
	known, err := sn.PrincipalKnown(v.Principal)
	if aclPermissionsNotFound(err) || (err == nil && !known) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	entry, err := sn.GetPrincipalPermissions(&[]string{v.Principal})
	if aclPermissionsNotFound(err) || (err == nil && entry == nil) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	clearEntry := scopedPermissionsClearDefault
	if r.spec.Clear != nil {
		clearEntry = r.spec.Clear
	}
	if err := clearEntry(ctx, sn, v.Principal, v.Permissions, r.timing()); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// scopedPermissionsClearDefault is the clear of the default engine.
func scopedPermissionsClearDefault(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string, _ scopedPermissionsTiming) error {
	return scopedPermissionsClear(ctx, sn, principal, declared)
}

// parseImport splits an import ID: through the spec's ParseImport, or as "<token>/<principal>".
func (r *scopedPermissionsResource) parseImport(id string) (scopedPermissionsImport, error) {
	if r.spec.ParseImport != nil {
		return r.spec.ParseImport(id)
	}
	idx := strings.LastIndex(id, "/")
	if idx <= 0 || idx == len(id)-1 {
		return scopedPermissionsImport{}, fmt.Errorf("expected `<token>/<principal>` (for example %q), got %q", r.spec.ImportExample, id)
	}
	scope, err := r.spec.ParseToken(id[:idx])
	if err != nil {
		return scopedPermissionsImport{}, err
	}
	return scopedPermissionsImport{Scope: scope, Principal: id[idx+1:], ID: id}, nil
}

// importable refuses an import of a principal the service does not know and of an entry that sets nothing.
func (r *scopedPermissionsResource) importable(ctx context.Context, imported scopedPermissionsImport, resp *resource.ImportStateResponse) bool {
	if r.notConfigured(&resp.Diagnostics, "Import") {
		return false
	}
	sn, token, err := r.namespace(ctx, scopedPermissionsValues{Scope: imported.Scope, Principal: imported.Principal})
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return false
	}
	known, err := sn.PrincipalKnown(imported.Principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return false
	}
	if !known {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("no active identity exists for the principal %q", imported.Principal))
		return false
	}
	readBack := scopedPermissionsRead
	if r.spec.ReadBack != nil {
		readBack = r.spec.ReadBack
	}
	current, found, err := readBack(sn, imported.Principal, nil)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return false
	}
	if !found {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("ACL token %q has no access control list", token))
		return false
	}
	if len(current) == 0 {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("principal %q holds no permissions on token %q: nothing to import", imported.Principal, token))
		return false
	}
	return true
}

// ImportState accepts `<token>/<principal>`, the resource id, or the ID format the spec parses.
func (r *scopedPermissionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	imported, err := r.parseImport(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	imported.Scope = aclPermissionsCanonicalScope(imported.Scope)
	if !r.importable(ctx, imported, resp) {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), imported.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), imported.Principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("timeouts"), aclPermissionsNullTimeoutsValue())...)
	for _, name := range r.spec.ScopeNames {
		val := types.StringNull()
		if s := imported.Scope[name]; s != "" {
			val = types.StringValue(s)
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), val)...)
	}
}
