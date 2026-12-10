package permissions

// acl_permissions_resource.go is the resource shared by the typed permissions resources built on
// aclPermissionsSpec: Create, Read, Update, Delete, import and the plan-time replace warning.

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/replaceplan"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

type aclPermissionsResource struct {
	spec   aclPermissionsSpec
	client *client.AggregatedClient
}

var (
	_ resource.Resource                = &aclPermissionsResource{}
	_ resource.ResourceWithConfigure   = &aclPermissionsResource{}
	_ resource.ResourceWithImportState = &aclPermissionsResource{}
	_ resource.ResourceWithModifyPlan  = &aclPermissionsResource{}
)

// newACLPermissionsResource returns the resource of a spec.
func newACLPermissionsResource(spec aclPermissionsSpec) resource.Resource {
	return &aclPermissionsResource{spec: spec}
}

// aclAttrGetter is satisfied by tfsdk.Plan, State and Config.
type aclAttrGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

// aclValues are the attribute values every typed resource carries.
type aclValues struct {
	Principal   string
	Permissions types.Map
	Replace     bool
	// Scope holds the value of every scope attribute ("" for a null or unknown one).
	Scope map[string]string
}

func (r *aclPermissionsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.TypeSuffix
}

func (r *aclPermissionsResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.spec.resourceSchema(ctx)
}

func (r *aclPermissionsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// notConfigured reports a resource that was never given the provider's client.
func (r *aclPermissionsResource) notConfigured(diags *diag.Diagnostics, op string) bool {
	if r.client == nil {
		diags.AddError("Client not configured", fmt.Sprintf("%s %s: provider client not configured", r.spec.typeName(), op))
		return true
	}
	return false
}

// values reads the shared and scope attributes from a plan or state.
func (r *aclPermissionsResource) values(ctx context.Context, g aclAttrGetter) (aclValues, diag.Diagnostics) {
	var diags diag.Diagnostics
	v := aclValues{Scope: make(map[string]string, len(r.spec.Scope))}
	var principal types.String
	var replace types.Bool
	diags.Append(g.GetAttribute(ctx, path.Root("principal"), &principal)...)
	diags.Append(g.GetAttribute(ctx, path.Root("permissions"), &v.Permissions)...)
	diags.Append(g.GetAttribute(ctx, path.Root("replace"), &replace)...)
	for _, scope := range r.spec.Scope {
		text, _, d := scope.read(ctx, g)
		diags.Append(d...)
		v.Scope[scope.Name] = text
	}
	v.Principal = principal.ValueString()
	v.Replace = replace.ValueBool()
	return v, diags
}

// configured returns the permissions a state or plan names.
func (v aclValues) configured(ctx context.Context) (map[string]string, diag.Diagnostics) {
	configPerms := map[string]string{}
	return configPerms, v.Permissions.ElementsAs(ctx, &configPerms, false)
}

func (r *aclPermissionsResource) write(ctx context.Context, op string, plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	if r.notConfigured(diags, op) {
		return
	}
	v, d := r.values(ctx, plan)
	diags.Append(d...)
	var planned timeouts.Value
	diags.Append(plan.GetAttribute(ctx, path.Root("timeouts"), &planned)...)
	if diags.HasError() {
		return
	}
	// This timeout is the length of the write-convergence wait, applied by the retry
	// helper under the request context. It is not a deadline on the whole operation:
	// that would end the wait with a context error instead of its "timed out" report.
	var timeout time.Duration
	if op == "Create" {
		timeout, d = planned.Create(ctx, aclPermissionsDefaultTimeout)
	} else {
		timeout, d = planned.Update(ctx, aclPermissionsDefaultTimeout)
	}
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	token, details, err := r.applyPermissions(ctx, v, timeout)
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return
	}
	state.Raw = plan.Raw
	diags.Append(state.SetAttribute(ctx, path.Root("id"), fmt.Sprintf("%s/%s", token, v.Principal))...)
	diags.Append(aclPermissionsSetComputed(ctx, state, details)...)
}

func (r *aclPermissionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.write(ctx, "Create", req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *aclPermissionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.write(ctx, "Update", req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *aclPermissionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.notConfigured(&resp.Diagnostics, "Read") {
		return
	}
	v, diags := r.values(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec := r.spec
	sn, err := spec.open(ctx, r.client, v.Scope)
	if err != nil && spec.Gone != nil && spec.Gone(err) {
		log.Printf("[INFO] %s: the object the permissions hang on is gone (%s); removing from state", spec.typeName(), err)
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", spec.namespaceDiagnostic(err))
		return
	}
	// A refresh reads through the same settle as the write, so a replica that still reports the effective
	// permissions as not set cannot put a diff in the plan.
	details, err := aclPermissionsSettledDetails(ctx, sn, v.Principal)
	if aclPermissionsNotFound(err) {
		log.Printf("[INFO] %s: ACL token %q not found; removing from state", spec.typeName(), sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.PrincipalFound {
		log.Printf("[INFO] %s: the service knows no active identity for principal %q; removing from state", spec.typeName(), v.Principal)
		resp.State.RemoveResource(ctx)
		return
	}
	configPerms, diags := v.configured(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !details.ACLExists && !aclPermissionsAllNotSet(configPerms) {
		log.Printf("[INFO] %s: ACL token %q not found; removing from state", spec.typeName(), sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(aclPermissionsSetManaged(ctx, &resp.State, details, configPerms)...)
}

func (r *aclPermissionsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.notConfigured(&resp.Diagnostics, "Delete") {
		return
	}
	v, diags := r.values(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec := r.spec
	sn, err := spec.open(ctx, r.client, v.Scope)
	if err != nil && spec.Gone != nil && spec.Gone(err) {
		// The permissions went with the object they hang on: nothing is left to clear.
		log.Printf("[INFO] %s: the object the permissions hang on is gone (%s); nothing to delete", spec.typeName(), err)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", spec.namespaceDiagnostic(err))
		return
	}
	// Nothing is written for a principal the service does not know or a token that has no ACL: there is no entry to clear.
	details, err := sn.GetPrincipalACEDetails(v.Principal)
	if aclPermissionsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.PrincipalFound || !details.ACLExists {
		return
	}
	configPerms, diags := v.configured(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := permissionsClearEntry(sn, v.Principal, configPerms); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState adopts an existing ACE. Read only returns the permissions that state names, so the
// import itself names every permission the ACE sets (allow or deny).
func (r *aclPermissionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r.notConfigured(&resp.Diagnostics, "Import") {
		return
	}
	spec := r.spec
	id, err := spec.ParseImport(ctx, r.client, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	id.Scope = aclPermissionsCanonicalScope(id.Scope)
	sn, err := spec.open(ctx, r.client, id.Scope)
	if err != nil && spec.Gone != nil && spec.Gone(err) && spec.GoneMessage != nil {
		resp.Diagnostics.AddError("Import error", spec.GoneMessage(id.Scope))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Import error", spec.namespaceDiagnostic(err))
		return
	}
	if spec.ImportCheck != nil {
		if err := spec.ImportCheck(id.Scope, id, sn); err != nil {
			resp.Diagnostics.AddError("Invalid import ID", err.Error())
			return
		}
	}
	// An import adopts what it reads, so it reads through the same settle as a refresh.
	details, err := aclPermissionsSettledDetails(ctx, sn, id.Principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.PrincipalFound {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("no active identity exists for the principal %q", id.Principal))
		return
	}
	if !details.ACLExists {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("ACL token %q has no access control list", sn.GetToken()))
		return
	}
	if len(aclPermissionsSetOnly(details)) == 0 {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("principal %q holds no permissions on token %q: nothing to import", id.Principal, sn.GetToken()))
		return
	}
	// The id is the canonical token the namespace reports, not the text of the import ID.
	stateID := fmt.Sprintf("%s/%s", sn.GetToken(), id.Principal)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), stateID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), id.Principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("timeouts"), aclPermissionsNullTimeoutsValue())...)
	for _, scope := range spec.Scope {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(scope.Name), scope.importValue(id.Scope[scope.Name]))...)
	}
	resp.Diagnostics.Append(aclPermissionsSetManaged(ctx, &resp.State, details, aclPermissionsSetOnly(details))...)
}

// ModifyPlan adds the warning that names the permissions an apply with replace = true clears.
func (r *aclPermissionsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r.client == nil || !replaceplan.PlanChangesTheResource(req) {
		return
	}
	var target permissionsReplaceTarget
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("principal"), &target.Principal)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("permissions"), &target.Permissions)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("replace"), &target.Replace)...)
	scope := make(map[string]string, len(r.spec.Scope))
	for _, s := range r.spec.Scope {
		text, value, d := s.read(ctx, req.Plan)
		resp.Diagnostics.Append(d...)
		target.Scope = append(target.Scope, value)
		scope[s.Name] = text
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(permissionsReplaceWarnings(ctx, r.spec.typeName(), target, func() (*securityhelper.SecurityNamespace, error) {
		sn, err := r.spec.open(ctx, r.client, scope)
		return permissionsNamespaceUnlessGone(sn, err, r.spec.Gone)
	})...)
}

// aclPermissionsNullTimeoutsValue is the value of a timeouts block that was not written.
func aclPermissionsNullTimeoutsValue() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}

// aclPermissionsCanonicalScope lower-cases the scope values that are UUIDs, so an import from an ID written in
// upper case matches a configuration written in the canonical form.
func aclPermissionsCanonicalScope(scope map[string]string) map[string]string {
	out := make(map[string]string, len(scope))
	for name, value := range scope {
		if permissionsUUIDRegex.MatchString(value) {
			value = strings.ToLower(value)
		}
		out[name] = value
	}
	return out
}
