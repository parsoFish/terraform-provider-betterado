package permissions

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
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &areaPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &areaPermissionsFrameworkResource{}
)

// areaPermissionsDefaultTimeout bounds how long Create and Update wait for the
// service to report the permissions that were written.
const areaPermissionsDefaultTimeout = 10 * time.Minute

var (
	areaPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	areaPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
)

type areaPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewAreaPermissionsResource returns a new framework resource for betterado_area_permissions.
func NewAreaPermissionsResource() resource.Resource {
	return &areaPermissionsFrameworkResource{}
}

type areaPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	Path                 types.String   `tfsdk:"path"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

func (r *areaPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_area_permissions"
}

func (r *areaPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages area (classification node) ACL permissions in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticStringDefault(""),
				Description: "The area path the permissions apply to. Without it the project's root area is used.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^$|\S`),
						"must not consist entirely of whitespace",
					),
				},
			},
			"principal": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(areaPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Permission name to `allow`, `deny` or `notset` (any letter case).",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(
						stringvalidator.OneOfCaseInsensitive(
							string(securityhelper.PermissionTypeValues.Allow),
							string(securityhelper.PermissionTypeValues.Deny),
							string(securityhelper.PermissionTypeValues.NotSet),
						),
					),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: "When true (the default) permissions the principal holds on this area that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of this area inherits permissions from its parent area. It is a property of the token, not of the principal; manage it with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal ends up with on this area (explicit and inherited, combined): every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal inherits from parent areas: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

func (r *areaPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *areaPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model areaPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, areaPermissionsDefaultTimeout)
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

func (r *areaPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model areaPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(ctx, &model)
	if areaPermissionsNotFound(err) {
		log.Printf("[INFO] betterado_area_permissions: area %q of project %q is gone; removing from state", model.Path.ValueString(), model.ProjectID.ValueString())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(model.Principal.ValueString())
	if areaPermissionsNotFound(err) {
		log.Printf("[INFO] betterado_area_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !details.ACLExists && areaPermissionsHoldsSetPermission(configPerms) {
		log.Printf("[INFO] betterado_area_permissions: ACL token %q has no access control list; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(areaPermissionsSetManaged(ctx, &model, details, configPerms)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// areaPermissionsHoldsSetPermission is true when any value is allow or deny: an
// ACL that is gone cannot hold those, whereas it can hold "notset" for everything.
func areaPermissionsHoldsSetPermission(perms map[string]string) bool {
	for _, v := range perms {
		if !strings.EqualFold(v, string(securityhelper.PermissionTypeValues.NotSet)) {
			return true
		}
	}
	return false
}

func (r *areaPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model areaPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, areaPermissionsDefaultTimeout)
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

func (r *areaPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model areaPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(ctx, &model)
	if areaPermissionsNotFound(err) {
		// The area went away with its ACL: nothing is left to clear.
		log.Printf("[INFO] betterado_area_permissions: area %q of project %q is gone; nothing to delete", model.Path.ValueString(), model.ProjectID.ValueString())
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	notsetMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action := range configPerms {
		notsetMap[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       notsetMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState adopts an existing ACE. The ID is "<project id>/<principal>" for the
// project's root area or "<project id>/<area path>/<principal>" (the path holds
// slashes, so the project is the first segment and the principal the last). Read
// only returns the permissions that state names, so the import itself names every
// permission the ACE sets (allow or deny).
func (r *areaPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, path, principal, err := parseAreaPermissionsImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	model := areaPermissionsModel{
		ProjectID: types.StringValue(projectID),
		Path:      types.StringValue(path),
		Principal: types.StringValue(principal),
		Replace:   types.BoolValue(true),
		Timeouts:  areaPermissionsNullTimeouts(),
	}
	sn, err := r.newSecurityNamespace(ctx, &model)
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.ACLExists {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("ACL token %q has no access control list", sn.GetToken()))
		return
	}
	set := map[string]string{}
	for action, perm := range details.Explicit {
		if perm != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(perm)
		}
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	resp.Diagnostics.Append(areaPermissionsSetManaged(ctx, &model, details, set)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func areaPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}

// ppStaticStringDefault provides a schema default value for a string attribute.
func ppStaticStringDefault(val string) defaults.String {
	return ppStaticStringDefaultVal{value: val}
}

type ppStaticStringDefaultVal struct {
	value string
}

func (d ppStaticStringDefaultVal) Description(_ context.Context) string {
	return fmt.Sprintf("Defaults to %q.", d.value)
}

func (d ppStaticStringDefaultVal) MarkdownDescription(ctx context.Context) string {
	return d.Description(ctx)
}

func (d ppStaticStringDefaultVal) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}
