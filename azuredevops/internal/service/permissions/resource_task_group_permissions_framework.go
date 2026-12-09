package permissions

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewTaskGroupPermissionsResource returns a new framework resource for betterado_task_group_permissions.
func NewTaskGroupPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: taskGroupPermissionsSpec()}
}

func taskGroupPermissionsSpec() scopedPermissionsSpec {
	return projectItemPermissionsSpec(taskGroupPermissionsKind)
}

// taskGroupPermissionsKind is what the task group permissions say about their item.
var taskGroupPermissionsKind = projectItemPermissionsKind{
	Suffix:                 "task_group",
	Noun:                   "task group",
	Description:            "Manages the ACL permissions of one principal on one task group (MetaTask security namespace) in Azure DevOps.",
	PermissionsDescription: "The permissions to set, as action name (Administer, Edit or Delete) to allow, deny or notset.",
	Namespace:              securityhelper.SecurityNamespaceIDValues.MetaTask,
	Token:                  taskGroupPermissionsToken,
}

// taskGroupPermissionsToken is the ACL token of a task group in the MetaTask namespace.
func taskGroupPermissionsToken(projectID, taskGroupID string) string {
	return fmt.Sprintf("%s/%s", projectID, taskGroupID)
}
