package permissions

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ resource.Resource                = &taskGroupPermissionsFrameworkResource{}
	_ resource.ResourceWithConfigure   = &taskGroupPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &taskGroupPermissionsFrameworkResource{}
)

const (
	// taskGroupPermissionsPollTimeout bounds how long a write waits for the ACL to read back.
	taskGroupPermissionsPollTimeout = 5 * time.Minute
	// taskGroupPermissionsPollInterval is the pause between two read-backs.
	taskGroupPermissionsPollInterval = 3 * time.Second
	// taskGroupPermissionsImportParts is the number of parts of an import id.
	taskGroupPermissionsImportParts = 3
)

// taskGroupPermissionsUUIDPattern matches a project or task group id.
var taskGroupPermissionsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type taskGroupPermissionsFrameworkResource struct {
	client *client.AggregatedClient
	// pollInterval and pollTimeout override the read-back timing; zero means the defaults.
	pollInterval time.Duration
	pollTimeout  time.Duration
}

func (r *taskGroupPermissionsFrameworkResource) pollTiming() (interval, timeout time.Duration) {
	interval, timeout = taskGroupPermissionsPollInterval, taskGroupPermissionsPollTimeout
	if r.pollInterval > 0 {
		interval = r.pollInterval
	}
	if r.pollTimeout > 0 {
		timeout = r.pollTimeout
	}
	return interval, timeout
}

// NewTaskGroupPermissionsResource returns a new framework resource for betterado_task_group_permissions.
func NewTaskGroupPermissionsResource() resource.Resource {
	return &taskGroupPermissionsFrameworkResource{}
}

type taskGroupPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	TaskGroupID types.String `tfsdk:"task_group_id"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`
}

func (r *taskGroupPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_group_permissions"
}

func (r *taskGroupPermissionsFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuidValidator := validate.UUIDStringCanonical()
	resp.Schema = schema.Schema{
		Description: "Manages the ACL permissions of one principal on one task group (MetaTask security namespace) in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ACL token and principal, joined by a slash.",
				PlanModifiers: []planmodifier.String{
					ppUseStateForUnknownString(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the task group belongs to.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{uuidValidator},
			},
			"task_group_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the task group.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{uuidValidator},
			},
			"principal": schema.StringAttribute{
				Required:      true,
				Description:   "The subject descriptor of the group or user the permissions are set for.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The permissions to set, as action name (Administer, Edit or Delete) to allow, deny or notset.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.ValueStringsAre(stringvalidator.OneOfCaseInsensitive("allow", "deny", "notset")),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: permissionsReplaceDescription("the task group"),
			},
		},
	}
}

func (r *taskGroupPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *taskGroupPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model taskGroupPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyPermissions(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taskGroupPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model taskGroupPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	current, err := taskGroupPermissionsCurrent(sn, model.Principal.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if current == nil {
		log.Printf("[INFO] betterado_task_group_permissions: ACL token %q not found; removing from state", sn.GetToken())
		resp.State.RemoveResource(ctx)
		return
	}

	var tracked map[string]string
	if !model.Permissions.IsNull() && !model.Permissions.IsUnknown() {
		tracked = map[string]string{}
		resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &tracked, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	permMap, diags := types.MapValueFrom(ctx, types.StringType, taskGroupPermissionsFilter(current, tracked))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taskGroupPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model taskGroupPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyPermissions(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *taskGroupPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model taskGroupPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	configPerms := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &configPerms, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	notSet := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action := range configPerms {
		notSet[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: model.Principal.ValueString(),
			Permissions:       notSet,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

// ImportState reads an id of the form <project_id>/<task_group_id>/<principal>. The permissions
// are then read back as every explicitly allowed or denied action of the principal.
func (r *taskGroupPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, taskGroupID, principal, err := taskGroupPermissionsParseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("task_group_id"), taskGroupID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("replace"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"),
		fmt.Sprintf("%s/%s", taskGroupPermissionsToken(projectID, taskGroupID), principal))...)
}

func (r *taskGroupPermissionsFrameworkResource) newSecurityNamespace(model *taskGroupPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	token := taskGroupPermissionsToken(model.ProjectID.ValueString(), model.TaskGroupID.ValueString())
	return securityhelper.NewSecurityNamespace(
		nil,
		r.client,
		securityhelper.SecurityNamespaceIDValues.MetaTask,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

func (r *taskGroupPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *taskGroupPermissionsModel) error {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return fmt.Errorf("creating security namespace: %w", err)
	}
	principal := model.Principal.ValueString()
	configPerms := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &configPerms, false); diags.HasError() {
		return fmt.Errorf("reading permissions from plan: %v", diags)
	}
	permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(configPerms))
	for action, value := range configPerms {
		permMap[securityhelper.ActionName(action)] = securityhelper.PermissionType(strings.ToLower(value))
	}
	replace := model.Replace.ValueBool()
	setPerm := []securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: replace,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       permMap,
		},
	}}
	if err := sn.SetPrincipalPermissions(&setPerm); err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}

	want := make(map[string]string, len(configPerms))
	for action, value := range configPerms {
		want[action] = strings.ToLower(value)
	}
	interval, timeout := r.pollTiming()
	err = taskGroupPermissionsWait(ctx, want, replace, interval, timeout,
		func() (map[string]string, error) { return taskGroupPermissionsCurrent(sn, principal) })
	if err != nil {
		return err
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	return nil
}

// taskGroupPermissionsToken is the ACL token of a task group in the MetaTask namespace.
func taskGroupPermissionsToken(projectID, taskGroupID string) string {
	return fmt.Sprintf("%s/%s", projectID, taskGroupID)
}

// taskGroupPermissionsParseImportID splits <project_id>/<task_group_id>/<principal>.
func taskGroupPermissionsParseImportID(id string) (projectID, taskGroupID, principal string, err error) {
	parts := strings.SplitN(id, "/", taskGroupPermissionsImportParts)
	if len(parts) != taskGroupPermissionsImportParts {
		return "", "", "", fmt.Errorf("expected an id of the form <project_id>/<task_group_id>/<principal>, got %q", id)
	}
	if !taskGroupPermissionsUUIDPattern.MatchString(parts[0]) {
		return "", "", "", fmt.Errorf("the project id %q is not a UUID", parts[0])
	}
	if !taskGroupPermissionsUUIDPattern.MatchString(parts[1]) {
		return "", "", "", fmt.Errorf("the task group id %q is not a UUID", parts[1])
	}
	if strings.TrimSpace(parts[2]) == "" {
		return "", "", "", fmt.Errorf("the principal of the id %q is empty", id)
	}
	return parts[0], parts[1], parts[2], nil
}

// taskGroupPermissionsCurrent reads the permissions the principal has on the token. It returns nil
// when the token has no ACL entry for the principal.
func taskGroupPermissionsCurrent(sn *securityhelper.SecurityNamespace, principal string) (map[string]string, error) {
	principalPermissions, err := sn.GetPrincipalPermissions(&[]string{principal})
	if err != nil {
		return nil, fmt.Errorf("getting principal permissions: %w", err)
	}
	if principalPermissions == nil {
		return nil, nil
	}
	current := map[string]string{}
	for _, entry := range *principalPermissions {
		for action, value := range entry.Permissions {
			current[string(action)] = strings.ToLower(string(value))
		}
	}
	return current, nil
}

// taskGroupPermissionsFilter keeps the tracked actions of the current permissions; a value that differs
// from the tracked one only in letter case keeps the tracked spelling, so "Allow" in the configuration
// does not show a change against the service's "allow". Without a tracked set (after an import) it keeps
// every explicitly allowed or denied action.
func taskGroupPermissionsFilter(current map[string]string, tracked map[string]string) map[string]string {
	filtered := map[string]string{}
	for action, value := range current {
		if tracked == nil {
			if value != string(securityhelper.PermissionTypeValues.NotSet) {
				filtered[action] = value
			}
			continue
		}
		if prior, ok := tracked[action]; ok {
			filtered[action] = permissionsValueKeepingCase(prior, value)
		}
	}
	return filtered
}

// taskGroupPermissionsWait polls read until it reports every wanted action with its wanted
// value, because the service can still serve the old ACL for a few seconds after a write.
func taskGroupPermissionsWait(ctx context.Context, want map[string]string, dropUnmanaged bool, interval, timeout time.Duration, read func() (map[string]string, error)) error {
	deadline := time.Now().Add(timeout)
	var last map[string]string
	for {
		current, err := read()
		if err != nil {
			return fmt.Errorf("polling permissions: %w", err)
		}
		last = current
		if taskGroupPermissionsReached(want, current, dropUnmanaged) {
			return nil
		}
		if time.Now().Add(interval).After(deadline) {
			return fmt.Errorf("the permissions did not read back as written within %s (wanted %v, last read %v)", timeout, want, last)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// taskGroupPermissionsReached reports whether current holds every wanted action with its wanted
// value; a wanted notset also holds when the action is absent. With dropUnmanaged (replace) every
// action that is not wanted must also read as not set.
func taskGroupPermissionsReached(want, current map[string]string, dropUnmanaged bool) bool {
	for action, value := range want {
		got, ok := current[action]
		if !ok {
			if value == string(securityhelper.PermissionTypeValues.NotSet) {
				continue
			}
			return false
		}
		if !strings.EqualFold(value, got) {
			return false
		}
	}
	return !dropUnmanaged || len(permissionsUnnamedStillSet(want, current)) == 0
}
