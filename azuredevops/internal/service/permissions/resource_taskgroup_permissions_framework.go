package permissions

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewTaskGroupPermissionsResource returns a new framework resource for
// betterado_taskgroup_permissions: one principal's permissions on the MetaTask
// security namespace, for every task group of a project or for one.
func NewTaskGroupPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: taskGroupPermissionsSpec()}
}

func taskGroupPermissionsSpec() scopedPermissionsSpec {
	return scopedPermissionsSpec{
		TypeSuffix:  "taskgroup_permissions",
		Description: "Manages the permissions of a user or group on task groups (the MetaTask security namespace): on every task group of a project, or on a single one.",
		Namespace:   securityhelper.SecurityNamespaceIDValues.MetaTask,
		ScopeNames:  []string{"project_id", "task_group_id"},
		ScopeAttributes: map[string]schema.Attribute{
			"project_id":    scopedPermissionsUUIDAttribute(true, "The ID of the project."),
			"task_group_id": scopedPermissionsUUIDAttribute(false, "The ID of one task group. When omitted the permissions apply to every task group of the project."),
		},
		Token: func(scope map[string]string) (string, error) {
			if scope["project_id"] == "" {
				return "", fmt.Errorf("project_id is required")
			}
			token := scope["project_id"]
			if scope["task_group_id"] != "" {
				token += "/" + scope["task_group_id"]
			}
			return token, nil
		},
		ParseToken: func(token string) (map[string]string, error) {
			parts, err := scopedPermissionsTokenParts(token, "", 1, 2)
			if err != nil {
				return nil, err
			}
			for _, p := range parts {
				if !scopedPermissionsUUID.MatchString(p) {
					return nil, fmt.Errorf("token %q: %q is not a UUID", token, p)
				}
			}
			scope := map[string]string{"project_id": parts[0]}
			if len(parts) == 2 {
				scope["task_group_id"] = parts[1]
			}
			return scope, nil
		},
		ImportExample: "00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001/vssgp.Uy0xLTk",
	}
}
