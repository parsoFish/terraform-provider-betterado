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
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// The release management service settles slowly after an ACL write (minutes under load): poll every 5s for 5m.
	releaseFolderPermissionsRootPath     = `\`
	releaseFolderPermissionsSyncTimeout  = 5 * time.Minute
	releaseFolderPermissionsSyncInterval = 5 * time.Second
)

var releaseFolderPermissionsPathPattern = regexp.MustCompile(`^\\([^\\/]+(\\[^\\/]+)*)?$`)

// NewReleaseFolderPermissionsResource returns a new framework resource for betterado_release_folder_permissions.
func NewReleaseFolderPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: releaseFolderPermissionsSpec()}
}

func releaseFolderPermissionsSpec() scopedPermissionsSpec {
	return scopedPermissionsSpec{
		TypeSuffix: "release_folder_permissions",
		Description: "Manages the permissions of a principal on a release folder in Azure DevOps " +
			"(ReleaseManagement security namespace, token `<project id>/<folder path>`). " +
			"The permissions apply to the release definitions in the folder and its sub-folders.",
		Namespace:  securityhelper.SecurityNamespaceIDValues.ReleaseManagement2,
		ScopeNames: []string{"project_id", "path"},
		ScopeAttributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the release folder belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"path": schema.StringAttribute{
				Required: true,
				Description: "The path of the release folder, backslash separated and starting with a backslash, " +
					"for example `\\Team\\Payments`. `\\` is the root folder.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(releaseFolderPermissionsPathPattern,
						"must be `\\` or a backslash separated path starting with a backslash and without a trailing one, for example `\\Team\\Payments`"),
				},
			},
		},
		Shared: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   aclPermissionsIDDescription,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"principal": schema.StringAttribute{
				Required:      true,
				Description:   "The descriptor of the group or user the permissions are set for.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(aclPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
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
		Token: func(scope map[string]string) (string, error) {
			return releaseFolderPermissionsToken(scope["project_id"], scope["path"]), nil
		},
		PollInterval: releaseFolderPermissionsSyncInterval,
		PollTimeout:  releaseFolderPermissionsSyncTimeout,
		Exists:       releaseFolderPermissionsExists,
		Missing: func(scope map[string]string) string {
			return fmt.Sprintf("release folder %q does not exist in project %s", scope["path"], scope["project_id"])
		},
		ParseImport: func(id string) (scopedPermissionsImport, error) {
			projectID, folderPath, principal, err := releaseFolderPermissionsParseID(id)
			if err != nil {
				return scopedPermissionsImport{}, err
			}
			return scopedPermissionsImport{Scope: map[string]string{"project_id": projectID, "path": folderPath}, Principal: principal, ID: id}, nil
		},
		Apply:    releaseFolderPermissionsApply,
		ReadBack: releaseFolderPermissionsReadBack,
		Clear: func(_ context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string, _ scopedPermissionsTiming) error {
			return permissionsClearEntry(sn, principal, declared)
		},
	}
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

// releaseFolderPermissionsExists reports whether the release folder exists; the root folder always does.
func releaseFolderPermissionsExists(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (bool, error) {
	projectID, folderPath := scope["project_id"], scope["path"]
	if folderPath == releaseFolderPermissionsRootPath {
		return true, nil
	}
	folders, err := c.ReleaseClient.GetFolders(ctx, releaseapi.GetFoldersArgs{Project: &projectID, Path: &folderPath})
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

// releaseFolderPermissionsReadBack returns what the principal holds on the folder: the declared permissions
// (notset where the entry names none) or, after an import, every one it allows or denies. The resource is
// gone when the principal has no entry and nothing is declared.
func releaseFolderPermissionsReadBack(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) (map[string]string, bool, error) {
	principalPermissions, err := sn.GetPrincipalPermissions(&[]string{principal})
	if err != nil {
		return nil, false, fmt.Errorf("getting principal permissions: %s", err)
	}
	hasACE := principalPermissions != nil && len(*principalPermissions) > 0
	if !hasACE && len(declared) == 0 {
		return nil, false, nil
	}
	current := map[string]string{}
	for action := range declared {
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
	return current, true, nil
}

// releaseFolderPermissionsApply writes the planned permissions and polls until the service reads them back.
func releaseFolderPermissionsApply(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, planned map[string]string, replace bool, timing scopedPermissionsTiming) error {
	want := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(planned))
	for action, value := range planned {
		want[securityhelper.ActionName(action)] = securityhelper.PermissionType(strings.ToLower(value))
	}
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

	deadline := time.Now().Add(timing.Timeout)
	for {
		current, err := sn.GetPrincipalPermissions(&[]string{principal})
		if err != nil {
			return fmt.Errorf("polling permissions: %w", err)
		}
		if releaseFolderPermissionsSynced(current, want, replace) {
			return nil
		}
		if !time.Now().Add(timing.Interval).Before(deadline) {
			return fmt.Errorf("timed out after %s waiting for the permissions of %s on token %q to be readable", timing.Timeout, principal, sn.GetToken())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(timing.Interval):
		}
	}
}

// releaseFolderPermissionsSynced reports whether the single principal's permissions read back match the wanted ones;
// with dropUnmanaged (replace) no other permission may still be set.
func releaseFolderPermissionsSynced(current *[]securityhelper.PrincipalPermission, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) bool {
	if current == nil || len(*current) == 0 {
		// No entry at all reads as every permission not set.
		for _, value := range want {
			if !strings.EqualFold(string(value), string(securityhelper.PermissionTypeValues.NotSet)) {
				return false
			}
		}
		return true
	}
	if len(*current) != 1 {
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
