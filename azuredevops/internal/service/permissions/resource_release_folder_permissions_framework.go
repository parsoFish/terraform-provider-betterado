package permissions

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

const (
	// releaseFolderPermissionsRootPath is the path of the root release folder.
	releaseFolderPermissionsRootPath = `\`
	// releaseFolderPermissionsSyncTimeout bounds the wait for a written ACL to become readable.
	releaseFolderPermissionsSyncTimeout = 5 * time.Minute
	// releaseFolderPermissionsSyncInterval is the pause between two reads while waiting for the ACL.
	releaseFolderPermissionsSyncInterval = 5 * time.Second
)

var (
	releaseFolderPermissionsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// A folder path is `\` (the root) or `\Name` / `\Name\Sub`: backslash separated, rooted, with no trailing separator.
	releaseFolderPermissionsPathPattern = regexp.MustCompile(`^\\([^\\/]+(\\[^\\/]+)*)?$`)
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &releaseFolderPermissionsFrameworkResource{}
	_ resource.ResourceWithConfigure   = &releaseFolderPermissionsFrameworkResource{}
	_ resource.ResourceWithImportState = &releaseFolderPermissionsFrameworkResource{}
)

// releaseFolderPermissionsFrameworkResource is the terraform-plugin-framework implementation of
// betterado_release_folder_permissions: the ACL of a release folder in the ReleaseManagement
// security namespace.
type releaseFolderPermissionsFrameworkResource struct {
	client       *client.AggregatedClient
	syncInterval time.Duration
	syncTimeout  time.Duration
}

// NewReleaseFolderPermissionsResource returns a new framework resource for betterado_release_folder_permissions.
func NewReleaseFolderPermissionsResource() resource.Resource {
	return &releaseFolderPermissionsFrameworkResource{
		syncInterval: releaseFolderPermissionsSyncInterval,
		syncTimeout:  releaseFolderPermissionsSyncTimeout,
	}
}

type releaseFolderPermissionsModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Path        types.String `tfsdk:"path"`
	Principal   types.String `tfsdk:"principal"`
	Permissions types.Map    `tfsdk:"permissions"`
	Replace     types.Bool   `tfsdk:"replace"`
}

func (r *releaseFolderPermissionsFrameworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_folder_permissions"
}

func (r *releaseFolderPermissionsFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the permissions of a principal on a release folder in Azure DevOps " +
			"(ReleaseManagement security namespace, token `<project id>/<folder path>`). " +
			"The permissions apply to the release definitions in the folder and its sub-folders.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The resource ID, formed as `<token>/<principal>`, for example `<project id>/Team/<principal>`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the release folder belongs to.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(releaseFolderPermissionsUUIDPattern, "must be a valid UUID"),
				},
			},
			"path": schema.StringAttribute{
				Required: true,
				Description: "The path of the release folder, backslash separated and starting with a backslash, " +
					"for example `\\Team\\Payments`. `\\` is the root folder.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(releaseFolderPermissionsPathPattern,
						"must be `\\` or a backslash separated path starting with a backslash and without a trailing one, for example `\\Team\\Payments`"),
				},
			},
			"principal": schema.StringAttribute{
				Required:    true,
				Description: "The descriptor of the group or user the permissions are set for.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Map of permission names (`ViewReleaseDefinition`, `EditReleaseDefinition`, `DeleteReleaseDefinition`, `ManageReleaseApprovers`, " +
					"`ManageReleases`, `ViewReleases`, `CreateReleases`, `EditReleaseEnvironment`, `DeleteReleaseEnvironment`, " +
					"`AdministerReleasePermissions`, `DeleteReleases`, `ManageDeployments`, `ManageReleaseSettings`) to `allow`, `deny` or `notset`.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.ValueStringsAre(stringvalidator.OneOf(
						string(securityhelper.PermissionTypeValues.Allow),
						string(securityhelper.PermissionTypeValues.Deny),
						string(securityhelper.PermissionTypeValues.NotSet),
					)),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: permissionsReplaceDescription("this folder"),
			},
		},
	}
}

func (r *releaseFolderPermissionsFrameworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// releaseFolderPermissionsToken is the ReleaseManagement token of a release folder: the project
// id, then the folder path with forward slashes. The root folder is the project id alone.
func releaseFolderPermissionsToken(projectID, folderPath string) string {
	relative := transformPath(folderPath)
	if relative == "" {
		return projectID
	}
	return projectID + "/" + relative
}

// releaseFolderPermissionsParseID splits `<token>/<principal>` into the project id, the folder
// path and the principal. The token is the project id followed by the folder path segments.
func releaseFolderPermissionsParseID(id string) (projectID, folderPath, principal string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) < 2 {
		return "", "", "", fmt.Errorf("invalid ID %q: expected <project id>/<folder path>/<principal>, or <project id>/<principal> for the root folder", id)
	}
	for _, part := range parts {
		if part == "" {
			return "", "", "", fmt.Errorf("invalid ID %q: it has an empty segment", id)
		}
	}
	projectID = parts[0]
	if _, parseErr := uuid.Parse(projectID); parseErr != nil {
		return "", "", "", fmt.Errorf("invalid ID %q: %q is not a project id", id, projectID)
	}
	principal = parts[len(parts)-1]
	folderPath = releaseFolderPermissionsRootPath
	if len(parts) > 2 {
		folderPath = `\` + strings.Join(parts[1:len(parts)-1], `\`)
	}
	return projectID, folderPath, principal, nil
}

func (r *releaseFolderPermissionsFrameworkResource) newSecurityNamespace(model *releaseFolderPermissionsModel) (*securityhelper.SecurityNamespace, error) {
	token := releaseFolderPermissionsToken(model.ProjectID.ValueString(), model.Path.ValueString())
	return securityhelper.NewSecurityNamespace(
		nil,
		r.client,
		securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) { return token, nil },
	)
}

// folderExists reports whether the release folder exists in the project. The root folder always does.
func (r *releaseFolderPermissionsFrameworkResource) folderExists(ctx context.Context, projectID, folderPath string) (bool, error) {
	if folderPath == releaseFolderPermissionsRootPath {
		return true, nil
	}
	folders, err := r.client.ReleaseClient.GetFolders(ctx, releaseapi.GetFoldersArgs{Project: &projectID, Path: &folderPath})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("reading release folder %q of project %s: %w", folderPath, projectID, err)
	}
	if folders != nil {
		for _, folder := range *folders {
			if folder.Path != nil && strings.EqualFold(*folder.Path, folderPath) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (r *releaseFolderPermissionsFrameworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_folder_permissions Create: provider client not configured")
		return
	}
	var model releaseFolderPermissionsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	exists, err := r.folderExists(ctx, model.ProjectID.ValueString(), model.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	if !exists {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("release folder %q does not exist in project %s", model.Path.ValueString(), model.ProjectID.ValueString()))
		return
	}
	if err := r.applyPermissions(ctx, &model); err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *releaseFolderPermissionsFrameworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_folder_permissions Update: provider client not configured")
		return
	}
	var model releaseFolderPermissionsModel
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

func (r *releaseFolderPermissionsFrameworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_folder_permissions Read: provider client not configured")
		return
	}
	var model releaseFolderPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	exists, err := r.folderExists(ctx, model.ProjectID.ValueString(), model.Path.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}
	if !exists {
		resp.State.RemoveResource(ctx)
		return
	}

	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}
	principalPermissions, err := sn.GetPrincipalPermissions(&[]string{model.Principal.ValueString()})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	hasACE := principalPermissions != nil && len(*principalPermissions) > 0

	// Report the permissions the configuration declares; after an import there is no configuration,
	// so report every permission that is explicitly allowed or denied.
	declared := map[string]string{}
	if !model.Permissions.IsNull() && !model.Permissions.IsUnknown() {
		resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &declared, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if !hasACE && len(declared) == 0 {
		// Nothing to report for the principal on this folder: it is gone, or an import found nothing.
		resp.State.RemoveResource(ctx)
		return
	}
	current := map[string]string{}
	for action := range declared {
		// A principal with no ACE has every declared permission not set.
		current[action] = string(securityhelper.PermissionTypeValues.NotSet)
	}
	if hasACE {
		for _, pp := range *principalPermissions {
			for action, perm := range pp.Permissions {
				if _, isDeclared := declared[string(action)]; isDeclared || (len(declared) == 0 && perm != securityhelper.PermissionTypeValues.NotSet) {
					current[string(action)] = string(perm)
				}
			}
		}
	}
	permMap, diags := types.MapValueFrom(ctx, types.StringType, current)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Permissions = permMap
	if model.Replace.IsNull() || model.Replace.IsUnknown() {
		model.Replace = types.BoolValue(true)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *releaseFolderPermissionsFrameworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_folder_permissions Delete: provider client not configured")
		return
	}
	var model releaseFolderPermissionsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := r.newSecurityNamespace(&model)
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("creating security namespace: %s", err))
		return
	}
	declared := map[string]string{}
	resp.Diagnostics.Append(model.Permissions.ElementsAs(ctx, &declared, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	notSet := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(declared))
	for action := range declared {
		notSet[securityhelper.ActionName(action)] = securityhelper.PermissionTypeValues.NotSet
	}
	err = sn.SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
		Replace: true,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: model.Principal.ValueString(),
			Permissions:       notSet,
		},
	}})
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("removing principal permissions: %s", err))
	}
}

func (r *releaseFolderPermissionsFrameworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, folderPath, principal, err := releaseFolderPermissionsParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("path"), folderPath)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("principal"), principal)...)
}

// applyPermissions writes the permissions and waits until the ACL reports them, then sets the ID.
func (r *releaseFolderPermissionsFrameworkResource) applyPermissions(ctx context.Context, model *releaseFolderPermissionsModel) error {
	sn, err := r.newSecurityNamespace(model)
	if err != nil {
		return fmt.Errorf("creating security namespace: %w", err)
	}
	principal := model.Principal.ValueString()
	planned := map[string]string{}
	if diags := model.Permissions.ElementsAs(ctx, &planned, false); diags.HasError() {
		return fmt.Errorf("reading the permissions from the plan: %v", diags)
	}
	want := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(planned))
	for action, value := range planned {
		want[securityhelper.ActionName(action)] = securityhelper.PermissionType(strings.ToLower(value))
	}
	replace := model.Replace.ValueBool()
	if err := sn.SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
		Replace:       replace,
		DropUnmanaged: replace,
		PrincipalPermission: securityhelper.PrincipalPermission{
			SubjectDescriptor: principal,
			Permissions:       want,
		},
	}}); err != nil {
		return fmt.Errorf("setting principal permissions: %w", err)
	}

	// The service is eventually consistent: wait, bounded, until a read reflects what was written.
	deadline := time.Now().Add(r.syncTimeout)
	for {
		current, err := sn.GetPrincipalPermissions(&[]string{principal})
		if err != nil {
			return fmt.Errorf("polling permissions: %w", err)
		}
		if releaseFolderPermissionsSynced(current, want, replace) {
			break
		}
		if !time.Now().Add(r.syncInterval).Before(deadline) {
			return fmt.Errorf("timed out after %s waiting for the permissions of %s on token %q to be readable", r.syncTimeout, principal, sn.GetToken())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.syncInterval):
		}
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%s", sn.GetToken(), principal))
	return nil
}

// releaseFolderPermissionsSynced reports whether the single principal's permissions read back match the wanted ones;
// with dropUnmanaged (replace) no other permission may still be set.
func releaseFolderPermissionsSynced(current *[]securityhelper.PrincipalPermission, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) bool {
	if current == nil || len(*current) != 1 {
		return false
	}
	for action, value := range want {
		got, ok := (*current)[0].Permissions[action]
		if !ok || !strings.EqualFold(string(value), string(got)) {
			return false
		}
	}
	if dropUnmanaged {
		for action, got := range (*current)[0].Permissions {
			if _, named := want[action]; !named && got != securityhelper.PermissionTypeValues.NotSet {
				return false
			}
		}
	}
	return true
}
