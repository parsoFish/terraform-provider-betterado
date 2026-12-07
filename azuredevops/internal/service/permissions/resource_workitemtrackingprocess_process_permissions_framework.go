package permissions

import (
	"context"
	"errors"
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
	_ resource.Resource                = &workitemtrackingprocessPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &workitemtrackingprocessPermissionsFrameworkResource{}
)

// witProcessPermissionsDefaultTimeout bounds how long Create and Update wait for the
// service to report the permissions that were written.
const witProcessPermissionsDefaultTimeout = 10 * time.Minute

var (
	witProcessPermissionsUUIDRegex     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	witProcessPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
)

type workitemtrackingprocessPermissionsFrameworkResource struct {
	client *client.AggregatedClient
}

// NewWorkItemTrackingProcessPermissionsResource returns a new framework resource for betterado_workitemtrackingprocess_process_permissions.
func NewWorkItemTrackingProcessPermissionsResource() resource.Resource {
	return &workitemtrackingprocessPermissionsFrameworkResource{}
}

type workitemtrackingprocessPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProcessID            types.String   `tfsdk:"process_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

func (r *workitemtrackingprocessPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_process_permissions"
}

func (r *workitemtrackingprocessPermissionsFrameworkResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages work item tracking process ACL permissions in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<acl token>/<principal>`; the ACL token is `$PROCESS:<process id>:` or, for a process that inherits from another, `$PROCESS:<parent id>:<process id>:`.",
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(witProcessPermissionsUUIDRegex, "must be a valid UUID"),
				},
			},
			"principal": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{
					ppRequiresReplaceString(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(witProcessPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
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
				Description: "When true (the default) permissions the principal holds on this process that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
			},
			"inherit_permissions": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the ACL of this process token inherits permissions from its parent token. It is a property of the token, not of the principal; manage it with `betterado_security_acl`.",
			},
			"effective_permissions": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The permissions the principal ends up with on this process (explicit and inherited, combined): every permission of the namespace mapped to `allow`, `deny` or `notset`.",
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

func (r *workitemtrackingprocessPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *workitemtrackingprocessPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model workitemtrackingprocessPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Create(ctx, witProcessPermissionsDefaultTimeout)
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

func (r *workitemtrackingprocessPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model workitemtrackingprocessPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newWitProcessPermissionsNamespace(ctx, r.client, model.ProcessID.ValueString())
	if errors.Is(err, errWitProcessPermissionsProcessGone) {
		log.Printf("[INFO] betterado_workitemtrackingprocess_process_permissions: process %s not found; removing from state", model.ProcessID.ValueString())
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	details, err := sn.GetPrincipalACEDetails(model.Principal.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.ACLExists {
		log.Printf("[INFO] betterado_workitemtrackingprocess_process_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(witProcessPermissionsSetManaged(ctx, &model, details, configPerms)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *workitemtrackingprocessPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model workitemtrackingprocessPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := model.Timeouts.Update(ctx, witProcessPermissionsDefaultTimeout)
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

func (r *workitemtrackingprocessPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model workitemtrackingprocessPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := newWitProcessPermissionsNamespace(ctx, r.client, model.ProcessID.ValueString())
	if errors.Is(err, errWitProcessPermissionsProcessGone) {
		// The process went away with its permissions: nothing is left to clear.
		log.Printf("[INFO] betterado_workitemtrackingprocess_process_permissions: process %s not found; nothing to delete", model.ProcessID.ValueString())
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

// ImportState adopts an existing ACE. The ID is "<acl token>/<principal descriptor>"
// (split at the last slash). Read only returns the permissions that state names, so the
// import itself names every permission the ACE sets (allow or deny).
func (r *workitemtrackingprocessPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	token, principal, processID, err := parseWitProcessPermissionsID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	model := workitemtrackingprocessPermissionsModel{
		ID:        types.StringValue(req.ID),
		ProcessID: types.StringValue(processID),
		Principal: types.StringValue(principal),
		Replace:   types.BoolValue(true),
		Timeouts:  witProcessPermissionsNullTimeouts(),
	}
	sn, err := newWitProcessPermissionsNamespace(ctx, r.client, processID)
	if errors.Is(err, errWitProcessPermissionsProcessGone) {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("process %s does not exist", processID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Import error", err.Error())
		return
	}
	if sn.GetToken() != token {
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("the ACL token of process %s is %q, not %q", processID, sn.GetToken(), token))
		return
	}
	details, err := sn.GetPrincipalACEDetails(principal)
	if err != nil {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.ACLExists {
		resp.Diagnostics.AddError("Import error", fmt.Sprintf("ACL token %q has no access control list", token))
		return
	}
	set := map[string]string{}
	for action, perm := range details.Explicit {
		if perm != securityhelper.PermissionTypeValues.NotSet {
			set[string(action)] = string(perm)
		}
	}
	resp.Diagnostics.Append(witProcessPermissionsSetManaged(ctx, &model, details, set)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func witProcessPermissionsNullTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
		"create": types.StringType,
		"update": types.StringType,
	})}
}
