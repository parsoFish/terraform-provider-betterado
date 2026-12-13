package permissions

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

// NewSecureFilePermissionsResource returns a new framework resource for betterado_secure_file_permissions.
func NewSecureFilePermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: secureFilePermissionsSpec()}
}

func secureFilePermissionsSpec() scopedPermissionsSpec {
	return projectItemPermissionsSpec(secureFilePermissionsKind)
}

// secureFilePermissionsKind is what the secure file permissions say about their item.
var secureFilePermissionsKind = projectItemPermissionsKind{
	Suffix:                 "secure_file",
	Noun:                   "secure file",
	Description:            "Manages the ACL permissions of one principal on one secure file (Library security namespace) in Azure DevOps.",
	PermissionsDescription: "The permissions to set, as action name (View, Administer, Create, ViewSecrets, Use or Owner) to allow, deny or notset.",
	Namespace:              securityhelper.SecurityNamespaceIDValues.Library,
	Token:                  secureFilePermissionsToken,
}

// secureFilePermissionsToken is the ACL token of a secure file in the Library namespace.
func secureFilePermissionsToken(projectID, secureFileID string) string {
	return fmt.Sprintf("Library/%s/SecureFile/%s", projectID, secureFileID)
}
