package permissions

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

var (
	_ resource.Resource                = &variableGroupPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &variableGroupPermissionsFrameworkResource{}
)

// variableGroupPermissionsDefaultTimeout bounds how long Create and Update wait for the
// service to report the permissions that were written.
const variableGroupPermissionsDefaultTimeout = 10 * time.Minute

type variableGroupPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewVariableGroupPermissionsResource returns a new framework resource for betterado_variable_group_permissions.
func NewVariableGroupPermissionsResource() resource.Resource {
	return &variableGroupPermissionsFrameworkResource{}
}

type variableGroupPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	VariableGroupID      types.String   `tfsdk:"variable_group_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

var (
	variableGroupPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	variableGroupPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
)

func (r *variableGroupPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_variable_group_permissions"
}

func (r *variableGroupPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the ACL permissions of a principal on a variable group in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`, for example `Library/<project id>/VariableGroup/<variable group id>/<principal descriptor>`; it is also the import ID.",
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
					stringvalidator.RegexMatches(variableGroupPermissionsUUIDRegex, "must be a valid UUID"),
				},
			},
			"variable_group_id": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
			},
			"principal": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(variableGroupPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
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
				Description: "When true (the default) permissions the principal holds on the variable group that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of the variable group token inherits permissions from its parent token. It is a property of the token, not of the principal; manage it with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal ends up with on the variable group (explicit and inherited, combined): every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"inherited_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal inherits from parent tokens: every permission of the namespace mapped to `allow`, `deny` or `notset`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true,
				Update: true,
			}),
		},
	}
}

func (r *variableGroupPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *variableGroupPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model variableGroupPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, variableGroupPermissionsDefaultTimeout)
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

func (r *variableGroupPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model variableGroupPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newVariableGroupPermissionsNamespace(r.client, model.ProjectID.ValueString(), model.VariableGroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(model.Principal.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !details.ACLExists && !variableGroupPermissionsAllNotSet(configPerms) {
		log.Printf("[INFO] betterado_variable_group_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(variableGroupPermissionsSetManaged(ctx, &model, details, configPerms)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *variableGroupPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model variableGroupPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, variableGroupPermissionsDefaultTimeout)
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

func (r *variableGroupPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model variableGroupPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newVariableGroupPermissionsNamespace(r.client, model.ProjectID.ValueString(), model.VariableGroupID.ValueString())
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

// ImportState adopts an existing ACE. The ID is "<acl token>/<principal descriptor>",
// that is "Library/<project id>/VariableGroup/<variable group id>/<principal>" (the
// token holds slashes, so it is split at the last one). Read only returns the permissions that state names, so the import
// itself names every permission the ACE sets (allow or deny).
func (r *variableGroupPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	token, principal, err := parseVariableGroupPermissionsID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	projectID, variableGroupID, err := variableGroupPermissionsFromToken(token)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	sn, err := newVariableGroupPermissionsNamespace(r.client, projectID, variableGroupID)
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
	model := variableGroupPermissionsModel{
		ID:              types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal)),
		ProjectID:       types.StringValue(projectID),
		VariableGroupID: types.StringValue(variableGroupID),
		Principal:       types.StringValue(principal),
		Replace:         types.BoolValue(true),
		Timeouts:        variableGroupPermissionsNullTimeouts(),
	}
	set := map[string]string{}
	for action, perm := range details.Explicit {
		if perm != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(perm)
		}
	}
	resp.Diagnostics.Append(variableGroupPermissionsSetManaged(ctx, &model, details, set)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func variableGroupPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}
