package permissions

// scoped_permissions_resource.go is the resource shell shared by the typed
// permission resources whose token is built from a few scope attributes
// (betterado_environment_permissions, betterado_agent_pool_permissions,
// betterado_taskgroup_permissions). Each supplies a scopedPermissionsSpec.

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"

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
}

var (
	scopedPermissionsNonBlank = regexp.MustCompile(`\S`)
	scopedPermissionsNoSlash  = regexp.MustCompile(`^[^/]*$`)
)

type scopedPermissionsResource struct {
	spec   scopedPermissionsSpec
	client *client.AggregatedClient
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

func (r *scopedPermissionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:    true,
			Description: "The resource ID, formed as `<token>/<principal>`.",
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
			Description: "Replace the principal's existing permissions on the token (true) or merge with them (false). Defaults to `true`.",
		},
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
	v := scopedPermissionsValues{Scope: map[string]string{}, Permissions: map[string]string{}}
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
	t, token, err := r.target(v)
	if err != nil {
		diags.AddError(op+" error", err.Error())
		return
	}
	if err := scopedPermissionsApply(ctx, r.client, t, v.Permissions, v.Replace); err != nil {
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
	t, _, err := r.target(v)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	current, found, err := scopedPermissionsRead(r.client, t, v.Permissions)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if !found {
		log.Printf("[INFO] betterado_%s: ACL for token %q not found; removing from state", r.spec.TypeSuffix, t.Token)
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
	t, _, err := r.target(v)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if err := scopedPermissionsClear(ctx, r.client, t, v.Permissions); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState accepts `<token>/<principal>`, the resource id.
func (r *scopedPermissionsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idx := strings.LastIndex(req.ID, "/")
	if idx <= 0 || idx == len(req.ID)-1 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("expected `<token>/<principal>` (for example %q), got %q", r.spec.ImportExample, req.ID))
		return
	}
	token, principal := req.ID[:idx], req.ID[idx+1:]
	scope, err := r.spec.ParseToken(token)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	for _, name := range r.spec.ScopeNames {
		val := types.StringNull()
		if s := scope[name]; s != "" {
			val = types.StringValue(s)
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), val)...)
	}
}
