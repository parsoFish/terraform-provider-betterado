package permissions

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const environmentPermissionsTokenPrefix = "Environments"

// NewEnvironmentPermissionsResource returns a new framework resource for
// betterado_environment_permissions: one principal's permissions on the
// Environment security namespace, for every environment of a project or for one.
func NewEnvironmentPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: environmentPermissionsSpec()}
}

func environmentPermissionsSpec() scopedPermissionsSpec {
	return scopedPermissionsSpec{
		TypeSuffix:  "environment_permissions",
		Description: "Manages the permissions of a user or group on pipeline environments (the Environment security namespace): on every environment of a project, or on a single one.",
		Namespace:   securityhelper.SecurityNamespaceIDValues.Environment,
		ScopeNames:  []string{"project_id", "environment_id"},
		ScopeAttributes: map[string]schema.Attribute{
			"project_id":     scopedPermissionsUUIDAttribute(true, "The ID of the project."),
			"environment_id": scopedPermissionsNumericAttribute("The ID of one environment. When omitted the permissions apply to every environment of the project."),
		},
		Token: func(scope map[string]string) (string, error) {
			if scope["project_id"] == "" {
				return "", fmt.Errorf("project_id is required")
			}
			token := environmentPermissionsTokenPrefix + "/" + scope["project_id"]
			if scope["environment_id"] != "" {
				token += "/" + scope["environment_id"]
			}
			return token, nil
		},
		ParseToken: func(token string) (map[string]string, error) {
			parts, err := scopedPermissionsTokenParts(token, environmentPermissionsTokenPrefix, 1, 2)
			if err != nil {
				return nil, err
			}
			if !scopedPermissionsUUID.MatchString(parts[0]) {
				return nil, fmt.Errorf("token %q: %q is not a project id", token, parts[0])
			}
			scope := map[string]string{"project_id": parts[0]}
			if len(parts) == 2 {
				if !scopedPermissionsNumeric.MatchString(parts[1]) {
					return nil, fmt.Errorf("token %q: %q is not an environment id", token, parts[1])
				}
				scope["environment_id"] = parts[1]
			}
			return scope, nil
		},
		ImportExample: "Environments/00000000-0000-0000-0000-000000000000/12/vssgp.Uy0xLTk",
	}
}
