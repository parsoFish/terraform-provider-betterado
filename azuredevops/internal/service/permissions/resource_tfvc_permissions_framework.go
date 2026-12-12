package permissions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// tfvcPermissionsRootToken is the root of every version control token: "$/<project id>[/<path>]".
	tfvcPermissionsRootToken = "$/"
)

var (
	// tfvcPermissionsSyncTimeout bounds (the version control service settles within seconds, so 2m is generous) the wait for a written ACE to become readable. A variable so a
	// unit test can shorten it.
	tfvcPermissionsSyncTimeout = 2 * time.Minute
	// tfvcPermissionsPollInterval is the wait between two reads while the service catches up with a write.
	tfvcPermissionsPollInterval time.Duration // zero: the retry package's default

	// tfvcPermissionsPathRE rejects a path that is blank or a full server path ("$/...").
	tfvcPermissionsPathRE = regexp.MustCompile(`^[^$\s]`)
)

// NewTfvcPermissionsResource returns a new framework resource for betterado_tfvc_permissions.
func NewTfvcPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: tfvcPermissionsSpec()}
}

func tfvcPermissionsSpec() scopedPermissionsSpec {
	return scopedPermissionsSpec{
		TypeSuffix:  "tfvc_permissions",
		Description: "Manages the permissions of one principal on a path of the Team Foundation Version Control (TFVC) repository of a project: the VersionControlItems security namespace.",
		Namespace:   securityhelper.SecurityNamespaceIDValues.VersionControlItems,
		PollTimeout: tfvcPermissionsSyncTimeout,
		ScopeNames:  []string{"project_id", "path"},
		ScopeAttributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the TFVC repository.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			"path": schema.StringAttribute{
				Optional:      true,
				Description:   "The path inside the project's TFVC repository, relative to the project root (for example \"src/app\"). Leave unset for the root of the project.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(tfvcPermissionsPathRE, "must be a path relative to the project root, not blank and not starting with \"$\""),
				},
			},
		},
		Shared: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   aclPermissionsIDDescription,
				PlanModifiers: []planmodifier.String{ppUseStateForUnknownString()},
			},
			"principal": schema.StringAttribute{
				Required:      true,
				Description:   "The subject descriptor of the group or user the permissions apply to.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(aclPermissionsNotBlankRegex, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
				Description: "Maps a VersionControlItems permission name (Read, PendChange, Checkin, Label, Lock, ReviseOther, UnlockOther, UndoOther, LabelOther, AdminProjectRights, CheckinOther, Merge, ManageBranch) to Allow, Deny or NotSet.",
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: permissionsReplaceDescription("this path"),
			},
		},
		Token: func(scope map[string]string) (string, error) {
			return tfvcPermissionsToken(scope["project_id"], scope["path"])
		},
		ParseImport: func(id string) (scopedPermissionsImport, error) {
			projectID, itemPath, principal, err := tfvcPermissionsParseID(id)
			if err != nil {
				return scopedPermissionsImport{}, err
			}
			return scopedPermissionsImport{Scope: map[string]string{"project_id": projectID, "path": itemPath}, Principal: principal, ID: id}, nil
		},
		Apply: func(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, planned map[string]string, replace bool, timing scopedPermissionsTiming) error {
			permMap := make(map[securityhelper.ActionName]securityhelper.PermissionType, len(planned))
			for action, value := range planned {
				permMap[securityhelper.ActionName(action)] = securityhelper.PermissionType(strings.ToLower(value))
			}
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
			return tfvcPermissionsWaitForSync(ctx, sn, principal, permMap, replace, timing.Timeout)
		},
		ReadBack: func(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) (map[string]string, bool, error) {
			principalPermissions, err := sn.GetPrincipalPermissions(&[]string{principal})
			if err != nil {
				return nil, false, fmt.Errorf("getting principal permissions: %w", err)
			}
			if principalPermissions == nil {
				return nil, false, nil
			}
			return tfvcPermissionsFromACE(principalPermissions, declared), true, nil
		},
		Clear: func(_ context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string, _ scopedPermissionsTiming) error {
			return permissionsClearEntry(sn, principal, declared)
		},
	}
}

// tfvcPermissionsParseID splits "$/<project id>[/<path>]/<principal>" into its parts.
func tfvcPermissionsParseID(id string) (projectID, itemPath, principal string, err error) {
	format := fmt.Errorf("import ID %q must be \"$/<project id>[/<path>]/<principal descriptor>\"", id)
	if !strings.HasPrefix(id, tfvcPermissionsRootToken) {
		return "", "", "", format
	}
	segments := strings.Split(strings.TrimPrefix(id, tfvcPermissionsRootToken), "/")
	if len(segments) < 2 {
		return "", "", "", format
	}
	for _, s := range segments {
		if s == "" {
			return "", "", "", format
		}
	}
	projectID = segments[0]
	if !permissionsUUIDRegex.MatchString(projectID) {
		return "", "", "", fmt.Errorf("import ID %q: the project must be given by its ID (a UUID), got %q", id, projectID)
	}
	principal = segments[len(segments)-1]
	itemPath = strings.Join(segments[1:len(segments)-1], "/")
	return projectID, itemPath, principal, nil
}

// tfvcPermissionsToken builds the ACL token of a path: "$/<project id>[/<path>]". The path is
// relative to the project root; backslashes are read as slashes and surrounding slashes dropped.
func tfvcPermissionsToken(projectID, itemPath string) (string, error) {
	if strings.TrimSpace(projectID) == "" {
		return "", errors.New("project_id is empty")
	}
	rel := strings.Trim(strings.ReplaceAll(itemPath, "\\", "/"), "/")
	token := tfvcPermissionsRootToken + projectID
	if rel == "" {
		return token, nil
	}
	for _, segment := range strings.Split(rel, "/") {
		if segment == "" || segment == ".." {
			return "", fmt.Errorf("path %q has an empty or \"..\" segment", itemPath)
		}
	}
	return token + "/" + rel, nil
}

// tfvcPermissionsFromACE reads the permissions of the single principal out of the ACL. With configured
// names it keeps only those, in the letter case the configuration spells them; with none (an import) it keeps every permission that is not NotSet.
func tfvcPermissionsFromACE(principalPermissions *[]securityhelper.PrincipalPermission, configPerms map[string]string) map[string]string {
	found := map[string]string{}
	for _, pp := range *principalPermissions {
		for action, perm := range pp.Permissions {
			if configPerms == nil {
				if perm != securityhelper.PermissionTypeValues.NotSet {
					found[string(action)] = string(perm)
				}
				continue
			}
			if prior, ok := configPerms[string(action)]; ok {
				found[string(action)] = permissionsValueKeepingCase(prior, string(perm))
			}
		}
	}
	return found
}

// tfvcPermissionsWaitForSync polls the ACL until it shows every permission that was written, because
// the service answers a read straight after a write with the previous entry. With dropUnmanaged (replace)
// every permission that is not written must also read as not set. It gives up with an error after
// tfvcPermissionsSyncTimeout.
func tfvcPermissionsWaitForSync(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool, timeout time.Duration) error {
	return retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("the permissions of %q on %q to be readable as written", principal, sn.GetToken()),
		Timeout:  timeout,
		Interval: tfvcPermissionsPollInterval,
		// Replicas answer reads one at a time: a single matching read was followed by a stale one.
		Stable: scopedPermissionsConfirmations,
	}, func(context.Context) (bool, error) {
		current, err := sn.GetPrincipalPermissions(&[]string{principal})
		if err != nil {
			return false, fmt.Errorf("polling permissions: %w", err)
		}
		return tfvcPermissionsMatch(current, want, dropUnmanaged), nil
	})
}

// tfvcPermissionsMatch reports whether the one principal read back holds every wanted permission and, with
// dropUnmanaged, no other.
func tfvcPermissionsMatch(current *[]securityhelper.PrincipalPermission, want map[securityhelper.ActionName]securityhelper.PermissionType, dropUnmanaged bool) bool {
	if current == nil || len(*current) == 0 {
		// no entry at all reads as every permission NotSet
		for _, w := range want {
			if !strings.EqualFold(string(w), string(securityhelper.PermissionTypeValues.NotSet)) {
				return false
			}
		}
		return true
	}
	if len(*current) != 1 {
		return false
	}
	for key, w := range want {
		got, ok := (*current)[0].Permissions[key]
		if !ok || !strings.EqualFold(string(w), string(got)) {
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
