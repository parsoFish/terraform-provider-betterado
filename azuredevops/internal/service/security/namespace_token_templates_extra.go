package security

// namespace_token_templates_extra.go holds the token builders for the security
// namespaces that betterado_security_namespace_token learned after its first
// templates: each builder names the token shape it produces, and the shapes were
// taken from the Azure DevOps namespace reference or read back from the live
// organisation's access control lists.

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// namespaceTokenZeroGUID is the team segment of a project-level dashboard token.
const namespaceTokenZeroGUID = "00000000-0000-0000-0000-000000000000"

// namespaceTokenIdentifier returns the trimmed value of an optional identifier and
// whether it was given (an empty value counts as not given).
func namespaceTokenIdentifier(identifiers map[string]string, key string) (string, bool) {
	value := strings.TrimSpace(identifiers[key])
	return value, value != ""
}

// namespaceTokenGUIDIdentifier returns an optional identifier that must be a GUID.
func namespaceTokenGUIDIdentifier(identifiers map[string]string, key string) (string, bool, error) {
	value, ok := namespaceTokenIdentifier(identifiers, key)
	if !ok {
		return "", false, nil
	}
	if _, err := uuid.Parse(value); err != nil {
		return "", true, fmt.Errorf("identifier %q must be a GUID, got %q", key, value)
	}
	return strings.ToLower(value), true, nil
}

// namespaceTokenIntIdentifier returns an optional identifier that must be a positive integer.
func namespaceTokenIntIdentifier(identifiers map[string]string, key string) (string, bool, error) {
	value, ok := namespaceTokenIdentifier(identifiers, key)
	if !ok {
		return "", false, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return "", true, fmt.Errorf("identifier %q must be a positive integer, got %q", key, value)
	}
	return strconv.Itoa(n), true, nil
}

// namespaceTokenRequiresParent fails when child is given without parent.
func namespaceTokenRequiresParent(identifiers map[string]string, child, parent string) error {
	if _, hasChild := namespaceTokenIdentifier(identifiers, child); !hasChild {
		return nil
	}
	if _, hasParent := namespaceTokenIdentifier(identifiers, parent); !hasParent {
		return fmt.Errorf("%s provided without %s; %s needs its parent %s to build the token", child, parent, child, parent)
	}
	return nil
}

// namespaceTokenSlashPath turns a folder path ("\a\b", "/a/b/") into "a/b".
func namespaceTokenSlashPath(path string) string {
	return strings.Trim(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"), "/")
}

// serviceEndpointsToken: endpoints/{project_id}[/{service_endpoint_id}].
func serviceEndpointsToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	token := "endpoints/" + project
	endpoint, hasEndpoint, err := namespaceTokenGUIDIdentifier(identifiers, "service_endpoint_id")
	if err != nil {
		return "", err
	}
	if hasEndpoint {
		token += "/" + endpoint
	}
	return token, nil
}

// accountAdminSecurityToken: the single organisation-ownership token.
func accountAdminSecurityToken(_ context.Context, _ map[string]string, _ *client.AggregatedClient) (string, error) {
	return "/Ownership", nil
}

// boardsExternalIntegrationToken: $/{project_id}.
func boardsExternalIntegrationToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	return "$/" + project, nil
}

// dashboardsPrivilegesToken: $/{project_id}[/{team_id}][/{dashboard_id}]; a
// project-level dashboard carries the zero GUID in the team segment.
func dashboardsPrivilegesToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	team, hasTeam, err := namespaceTokenGUIDIdentifier(identifiers, "team_id")
	if err != nil {
		return "", err
	}
	dashboard, hasDashboard, err := namespaceTokenGUIDIdentifier(identifiers, "dashboard_id")
	if err != nil {
		return "", err
	}
	token := "$/" + project
	if hasTeam {
		token += "/" + team
	} else if hasDashboard {
		token += "/" + namespaceTokenZeroGUID
	}
	if hasDashboard {
		token += "/" + dashboard
	}
	return token, nil
}

// distributedTaskToken: AgentPools/{id}, DeploymentPools/{id} or
// AgentQueues/{project_id}[/{agent_queue_id}]; exactly one family per token.
func distributedTaskToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	pool, hasPool, err := namespaceTokenIntIdentifier(identifiers, "agent_pool_id")
	if err != nil {
		return "", err
	}
	deployment, hasDeployment, err := namespaceTokenIntIdentifier(identifiers, "deployment_pool_id")
	if err != nil {
		return "", err
	}
	project, hasProject, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	queue, hasQueue, err := namespaceTokenIntIdentifier(identifiers, "agent_queue_id")
	if err != nil {
		return "", err
	}
	if err := namespaceTokenRequiresParent(identifiers, "agent_queue_id", "project_id"); err != nil {
		return "", err
	}
	families := 0
	for _, given := range []bool{hasPool, hasDeployment, hasProject} {
		if given {
			families++
		}
	}
	if families != 1 {
		return "", fmt.Errorf("exactly one of agent_pool_id, deployment_pool_id or project_id (with optional agent_queue_id) must be provided")
	}
	switch {
	case hasPool:
		return "AgentPools/" + pool, nil
	case hasDeployment:
		return "DeploymentPools/" + deployment, nil
	case hasQueue:
		return fmt.Sprintf("AgentQueues/%s/%s", project, queue), nil
	}
	return "AgentQueues/" + project, nil
}

// environmentToken: Environments/{project_id}[/{environment_id}].
func environmentToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	environment, hasEnvironment, err := namespaceTokenIntIdentifier(identifiers, "environment_id")
	if err != nil {
		return "", err
	}
	token := "Environments/" + project
	if hasEnvironment {
		token += "/" + environment
	}
	return token, nil
}

// identityToken: {project_id}[\{group_id}].
func identityToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	group, hasGroup, err := namespaceTokenGUIDIdentifier(identifiers, "group_id")
	if err != nil {
		return "", err
	}
	if hasGroup {
		return project + "\\" + group, nil
	}
	return project, nil
}

// libraryToken: Library/{project_id}[/VariableGroup/{variable_group_id}].
func libraryToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	group, hasGroup, err := namespaceTokenIntIdentifier(identifiers, "variable_group_id")
	if err != nil {
		return "", err
	}
	token := "Library/" + project
	if hasGroup {
		token += "/VariableGroup/" + group
	}
	return token, nil
}

// metaTaskToken: {project_id}[/{parent_task_group_id}][/{task_group_id}].
func metaTaskToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	if err := namespaceTokenRequiresParent(identifiers, "parent_task_group_id", "task_group_id"); err != nil {
		return "", err
	}
	parent, hasParent, err := namespaceTokenGUIDIdentifier(identifiers, "parent_task_group_id")
	if err != nil {
		return "", err
	}
	task, hasTask, err := namespaceTokenGUIDIdentifier(identifiers, "task_group_id")
	if err != nil {
		return "", err
	}
	token := project
	if hasParent {
		token += "/" + parent
	}
	if hasTask {
		token += "/" + task
	}
	return token, nil
}

// planToken: Plan, Plan/{project_id} or Plan/{project_id}/{plan_id}.
func planToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	if err := namespaceTokenRequiresParent(identifiers, "plan_id", "project_id"); err != nil {
		return "", err
	}
	project, hasProject, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	plan, hasPlan, err := namespaceTokenGUIDIdentifier(identifiers, "plan_id")
	if err != nil {
		return "", err
	}
	switch {
	case hasPlan:
		return fmt.Sprintf("Plan/%s/%s", project, plan), nil
	case hasProject:
		return "Plan/" + project, nil
	}
	return "Plan", nil
}

// releaseManagementToken: {project_id}[/{folder path}][/{definition_id}[/Environment/{environment_id}]].
// A definition's folder is read from the release API when path is not given.
func releaseManagementToken(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	definition, hasDefinition, err := namespaceTokenIntIdentifier(identifiers, "definition_id")
	if err != nil {
		return "", err
	}
	environment, hasEnvironment, err := namespaceTokenIntIdentifier(identifiers, "environment_id")
	if err != nil {
		return "", err
	}
	if err := namespaceTokenRequiresParent(identifiers, "environment_id", "definition_id"); err != nil {
		return "", err
	}
	rawPath, hasPath := namespaceTokenIdentifier(identifiers, "path")
	folder := namespaceTokenSlashPath(rawPath)

	if hasDefinition && !hasPath {
		definitionID, convErr := strconv.Atoi(definition)
		if convErr != nil {
			return "", fmt.Errorf("invalid definition_id: %w", convErr)
		}
		def, getErr := clients.ReleaseClient.GetReleaseDefinition(ctx, release.GetReleaseDefinitionArgs{
			Project:      converter.String(project),
			DefinitionId: converter.Int(definitionID),
		})
		if getErr != nil {
			return "", fmt.Errorf("error getting release definition: %w", getErr)
		}
		if def == nil {
			return "", fmt.Errorf("release definition %d not found in project %s", definitionID, project)
		}
		if def.Path != nil {
			folder = namespaceTokenSlashPath(*def.Path)
		}
	}

	token := project
	if folder != "" {
		token += "/" + folder
	}
	if hasDefinition {
		token += "/" + definition
	}
	if hasEnvironment {
		token += "/Environment/" + environment
	}
	return token, nil
}

// utilizationPermissionsToken: the single root token.
func utilizationPermissionsToken(_ context.Context, _ map[string]string, _ *client.AggregatedClient) (string, error) {
	return "/", nil
}

// versionControlItemsToken: $, $/{project_name} or $/{project_name}/{path}; TFVC
// tokens carry the project's name, not its id.
func versionControlItemsToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	if err := namespaceTokenRequiresParent(identifiers, "path", "project_name"); err != nil {
		return "", err
	}
	name, hasName := namespaceTokenIdentifier(identifiers, "project_name")
	if !hasName {
		return "$", nil
	}
	token := "$/" + name
	if rawPath, hasPath := namespaceTokenIdentifier(identifiers, "path"); hasPath {
		if path := namespaceTokenSlashPath(rawPath); path != "" {
			token += "/" + path
		}
	}
	return token, nil
}

// workItemTrackingAdministrationToken: the single administration token.
func workItemTrackingAdministrationToken(_ context.Context, _ map[string]string, _ *client.AggregatedClient) (string, error) {
	return "WorkItemTrackingPrivileges", nil
}

// workItemTrackingProvisionToken: $/{project_id}.
func workItemTrackingProvisionToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	project, _, err := namespaceTokenGUIDIdentifier(identifiers, "project_id")
	if err != nil {
		return "", err
	}
	return "$/" + project, nil
}

// workspacesToken: / for the root, /{workspace_name};{owner_id} for one workspace.
func workspacesToken(_ context.Context, identifiers map[string]string, _ *client.AggregatedClient) (string, error) {
	name, hasName := namespaceTokenIdentifier(identifiers, "workspace_name")
	owner, hasOwner := namespaceTokenIdentifier(identifiers, "owner_id")
	if hasName != hasOwner {
		return "", fmt.Errorf("workspace_name and owner_id must be provided together")
	}
	if !hasName {
		return "/", nil
	}
	return fmt.Sprintf("/%s;%s", name, owner), nil
}

// extraNamespaceTokenTemplates is merged into namespaceTokenTemplates.
var extraNamespaceTokenTemplates = map[utils.SecurityNamespaceID]TokenTemplate{
	utils.SecurityNamespaceIDValues.AccountAdminSecurity: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc:           accountAdminSecurityToken,
	},
	utils.SecurityNamespaceIDValues.BoardsExternalIntegration: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{},
		BuildFunc:           boardsExternalIntegrationToken,
	},
	utils.SecurityNamespaceIDValues.DashboardsPrivileges: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"team_id", "dashboard_id"},
		BuildFunc:           dashboardsPrivilegesToken,
	},
	utils.SecurityNamespaceIDValues.DistributedTask: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"agent_pool_id", "deployment_pool_id", "project_id", "agent_queue_id"},
		BuildFunc:           distributedTaskToken,
	},
	utils.SecurityNamespaceIDValues.Environment: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"environment_id"},
		BuildFunc:           environmentToken,
	},
	utils.SecurityNamespaceIDValues.Identity: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"group_id"},
		BuildFunc:           identityToken,
	},
	utils.SecurityNamespaceIDValues.Library: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"variable_group_id"},
		BuildFunc:           libraryToken,
	},
	utils.SecurityNamespaceIDValues.MetaTask: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"task_group_id", "parent_task_group_id"},
		BuildFunc:           metaTaskToken,
	},
	utils.SecurityNamespaceIDValues.Plan: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"project_id", "plan_id"},
		BuildFunc:           planToken,
	},
	utils.SecurityNamespaceIDValues.ReleaseManagement2: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"path", "definition_id", "environment_id"},
		BuildFunc:           releaseManagementToken,
	},
	utils.SecurityNamespaceIDValues.UtilizationPermissions: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc:           utilizationPermissionsToken,
	},
	utils.SecurityNamespaceIDValues.VersionControlItems: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"project_name", "path"},
		BuildFunc:           versionControlItemsToken,
	},
	utils.SecurityNamespaceIDValues.WorkItemTrackingAdministration: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc:           workItemTrackingAdministrationToken,
	},
	utils.SecurityNamespaceIDValues.WorkItemTrackingProvision: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{},
		BuildFunc:           workItemTrackingProvisionToken,
	},
	utils.SecurityNamespaceIDValues.Workspaces: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"workspace_name", "owner_id"},
		BuildFunc:           workspacesToken,
	},
}

// init merges the extra templates into the registry; a namespace registered twice is a programming error.
func init() {
	for id, template := range extraNamespaceTokenTemplates {
		if _, exists := namespaceTokenTemplates[id]; exists {
			panic(fmt.Sprintf("security namespace %s has two token templates", uuid.UUID(id)))
		}
		namespaceTokenTemplates[id] = template
	}
}
