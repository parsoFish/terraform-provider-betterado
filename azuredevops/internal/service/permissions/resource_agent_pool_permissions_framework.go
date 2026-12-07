package permissions

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
)

const (
	agentPoolPermissionsPoolPrefix  = "AgentPools"
	agentPoolPermissionsQueuePrefix = "AgentQueues"
)

// NewAgentPoolPermissionsResource returns a new framework resource for
// betterado_agent_pool_permissions: one principal's permissions on the
// DistributedTask security namespace, for an organisation agent pool, for every
// agent queue of a project, or for one agent queue.
func NewAgentPoolPermissionsResource() resource.Resource {
	return &scopedPermissionsResource{spec: agentPoolPermissionsSpec()}
}

func agentPoolPermissionsSpec() scopedPermissionsSpec {
	return scopedPermissionsSpec{
		TypeSuffix:  "agent_pool_permissions",
		Description: "Manages the permissions of a user or group on agent pools and agent queues (the DistributedTask security namespace). Set `agent_pool_id` for an organisation agent pool, or `project_id` (optionally with `queue_id`) for the agent queues of a project.",
		Namespace:   securityhelper.SecurityNamespaceIDValues.DistributedTask,
		ScopeNames:  []string{"agent_pool_id", "project_id", "queue_id"},
		ScopeAttributes: map[string]schema.Attribute{
			"agent_pool_id": scopedPermissionsNumericAttribute("The ID of an organisation agent pool. Conflicts with `project_id` and `queue_id`."),
			"project_id":    scopedPermissionsUUIDAttribute(false, "The ID of a project. Without `queue_id` the permissions apply to every agent queue of the project."),
			"queue_id":      scopedPermissionsNumericAttribute("The ID of one agent queue of `project_id`."),
		},
		Validators: []resource.ConfigValidator{
			resourcevalidator.ExactlyOneOf(path.MatchRoot("agent_pool_id"), path.MatchRoot("project_id")),
			resourcevalidator.Conflicting(path.MatchRoot("agent_pool_id"), path.MatchRoot("queue_id")),
		},
		Token: func(scope map[string]string) (string, error) {
			switch {
			case scope["agent_pool_id"] != "":
				return agentPoolPermissionsPoolPrefix + "/" + scope["agent_pool_id"], nil
			case scope["project_id"] != "":
				token := agentPoolPermissionsQueuePrefix + "/" + scope["project_id"]
				if scope["queue_id"] != "" {
					token += "/" + scope["queue_id"]
				}
				return token, nil
			}
			return "", fmt.Errorf("one of agent_pool_id or project_id is required")
		},
		ParseToken: func(token string) (map[string]string, error) {
			if poolParts, err := scopedPermissionsTokenParts(token, agentPoolPermissionsPoolPrefix, 1, 1); err == nil {
				if !scopedPermissionsNumeric.MatchString(poolParts[0]) {
					return nil, fmt.Errorf("token %q: %q is not an agent pool id", token, poolParts[0])
				}
				return map[string]string{"agent_pool_id": poolParts[0]}, nil
			}
			parts, err := scopedPermissionsTokenParts(token, agentPoolPermissionsQueuePrefix, 1, 2)
			if err != nil {
				return nil, fmt.Errorf("token %q is neither %s/<pool id> nor %s/<project id>[/<queue id>]", token, agentPoolPermissionsPoolPrefix, agentPoolPermissionsQueuePrefix)
			}
			if !scopedPermissionsUUID.MatchString(parts[0]) {
				return nil, fmt.Errorf("token %q: %q is not a project id", token, parts[0])
			}
			scope := map[string]string{"project_id": parts[0]}
			if len(parts) == 2 {
				if !scopedPermissionsNumeric.MatchString(parts[1]) {
					return nil, fmt.Errorf("token %q: %q is not an agent queue id", token, parts[1])
				}
				scope["queue_id"] = parts[1]
			}
			return scope, nil
		},
		ImportExample: "AgentPools/12/vssgp.Uy0xLTk",
	}
}
