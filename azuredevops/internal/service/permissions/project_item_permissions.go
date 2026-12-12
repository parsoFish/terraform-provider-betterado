package permissions

// project_item_permissions.go is what the task group and secure file permissions share: one principal's
// permissions on one item of a project, the token being built from the project and the item, the read-back
// being the principal's whole entry on the token, and the wait polling that entry until it reads as written.

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// projectItemPermissionsPollTimeout and projectItemPermissionsPollInterval bound the wait for a write
	// to read back. Task group and secure file ACLs are served by the build and library services, which settle
	// more slowly than the security service: 5m at 3s keeps the load on them low.
	projectItemPermissionsPollTimeout  = 5 * time.Minute
	projectItemPermissionsPollInterval = 3 * time.Second
	// projectItemPermissionsImportParts is the parts of an import ID: project, item, principal.
	projectItemPermissionsImportParts = 3
)

var projectItemPermissionsNotBlank = regexp.MustCompile(`\S`)

// projectItemPermissionsKind says which kind of item a permissions type is on.
type projectItemPermissionsKind struct {
	// Suffix is the type name after the provider prefix: "task_group".
	Suffix string
	// Noun is what the item is called in words: "task group".
	Noun string
	// Description is the schema description of the resource.
	Description string
	// PermissionsDescription describes the permissions attribute.
	PermissionsDescription string
	Namespace              securityhelper.SecurityNamespaceID
	// Token is the ACL token of an item.
	Token func(projectID, itemID string) string
}

// projectItemPermissionsSpec is the spec of the permissions on one kind of item.
func projectItemPermissionsSpec(kind projectItemPermissionsKind) scopedPermissionsSpec {
	idName := kind.Suffix + "_id"
	return scopedPermissionsSpec{
		TypeSuffix:  kind.Suffix + "_permissions",
		Description: kind.Description,
		Namespace:   kind.Namespace,
		ScopeNames:  []string{"project_id", idName},
		ScopeAttributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the " + kind.Noun + " belongs to.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
			},
			idName: schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the " + kind.Noun + ".",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators:    []validator.String{validate.UUIDStringCanonical()},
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
				Description:   "The subject descriptor of the group or user the permissions are set for.",
				PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(projectItemPermissionsNotBlank, "must not be empty or consist entirely of whitespace"),
				},
			},
			"permissions": schema.MapAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: kind.PermissionsDescription,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.ValueStringsAre(stringvalidator.OneOfCaseInsensitive("allow", "deny", "notset")),
				},
			},
			"replace": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     ppStaticBool(true),
				Description: permissionsReplaceDescription("the " + kind.Noun),
			},
		},
		Token: func(scope map[string]string) (string, error) {
			return kind.Token(scope["project_id"], scope[idName]), nil
		},
		PollInterval: projectItemPermissionsPollInterval,
		PollTimeout:  projectItemPermissionsPollTimeout,
		ParseImport: func(id string) (scopedPermissionsImport, error) {
			projectID, itemID, principal, err := projectItemPermissionsParseImportID(kind, id)
			if err != nil {
				return scopedPermissionsImport{}, err
			}
			return scopedPermissionsImport{
				Scope:     map[string]string{"project_id": projectID, idName: itemID},
				Principal: principal,
				ID:        fmt.Sprintf("%s/%s", kind.Token(projectID, itemID), principal),
			}, nil
		},
		ReadBack: func(sn *securityhelper.SecurityNamespace, principal string, declared map[string]string) (map[string]string, bool, error) {
			current, err := projectItemPermissionsCurrent(sn, principal)
			if err != nil || current == nil {
				return nil, false, err
			}
			return projectItemPermissionsFilter(current, declared), true, nil
		},
		Apply: projectItemPermissionsApply,
		Clear: func(_ context.Context, sn *securityhelper.SecurityNamespace, principal string, declared map[string]string, _ scopedPermissionsTiming) error {
			return permissionsClearEntry(sn, principal, declared)
		},
	}
}

// projectItemPermissionsParseImportID splits <project_id>/<item_id>/<principal>.
func projectItemPermissionsParseImportID(kind projectItemPermissionsKind, id string) (projectID, itemID, principal string, err error) {
	parts := strings.SplitN(id, "/", projectItemPermissionsImportParts)
	if len(parts) != projectItemPermissionsImportParts {
		return "", "", "", fmt.Errorf("expected an id of the form <project_id>/<%s_id>/<principal>, got %q", kind.Suffix, id)
	}
	if !permissionsUUIDRegex.MatchString(parts[0]) {
		return "", "", "", fmt.Errorf("the project id %q is not a UUID", parts[0])
	}
	if !permissionsUUIDRegex.MatchString(parts[1]) {
		return "", "", "", fmt.Errorf("the %s id %q is not a UUID", kind.Noun, parts[1])
	}
	if strings.TrimSpace(parts[2]) == "" {
		return "", "", "", fmt.Errorf("the principal of the id %q is empty", id)
	}
	return parts[0], parts[1], parts[2], nil
}

// projectItemPermissionsApply writes the planned permissions and waits until they read back as written.
func projectItemPermissionsApply(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string, planned map[string]string, replace bool, timing scopedPermissionsTiming) error {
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
	want := make(map[string]string, len(planned))
	for action, value := range planned {
		want[action] = strings.ToLower(value)
	}
	return projectItemPermissionsWait(ctx, want, replace, timing.Interval, timing.Timeout,
		func() (map[string]string, error) { return projectItemPermissionsCurrent(sn, principal) })
}

// projectItemPermissionsCurrent returns every action the principal's entry on the token holds, as
// allow, deny or notset; nil when the token has no entry for it.
func projectItemPermissionsCurrent(sn *securityhelper.SecurityNamespace, principal string) (map[string]string, error) {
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

// projectItemPermissionsFilter keeps the tracked actions of the current permissions; a value that differs
// from the tracked one only in letter case keeps the tracked spelling, so "Allow" in the configuration
// does not show a change against the service's "allow". Without a tracked set (after an import) it keeps
// every explicitly allowed or denied action.
func projectItemPermissionsFilter(current map[string]string, tracked map[string]string) map[string]string {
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

// projectItemPermissionsWait polls read until it reports every wanted action with its wanted
// value, because the service can still serve the old ACL for a few seconds after a write.
func projectItemPermissionsWait(ctx context.Context, want map[string]string, dropUnmanaged bool, interval, timeout time.Duration, read func() (map[string]string, error)) error {
	var last map[string]string
	err := retry.Until(ctx, retry.Options{
		What:     "the permissions to read back as written",
		Timeout:  timeout,
		Interval: interval,
	}, func(context.Context) (bool, error) {
		current, err := read()
		if err != nil {
			return false, fmt.Errorf("polling permissions: %w", err)
		}
		last = current
		return projectItemPermissionsReached(want, current, dropUnmanaged), nil
	})
	return retry.Describe(err, func(t *retry.TimeoutError) string {
		return fmt.Sprintf("the permissions did not read back as written within %s (wanted %v, last read %v)", t.Timeout, want, last)
	})
}

// projectItemPermissionsReached reports whether current holds every wanted action with its wanted
// value; a wanted notset also holds when the action is absent. With dropUnmanaged (replace) every
// action that is not wanted must also read as not set.
func projectItemPermissionsReached(want, current map[string]string, dropUnmanaged bool) bool {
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
