package security

// namespace_token_helpers.go holds the shared token-template registry and helper
// functions of betterado_security_namespace_token.

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TokenTemplate defines the structure for generating tokens for a namespace.
type TokenTemplate struct {
	// RequiredIdentifiers are the identifiers that must be provided
	RequiredIdentifiers []string
	// OptionalIdentifiers are the identifiers that may be provided
	OptionalIdentifiers []string
	// BuildFunc is the function to build the token (receives identifiers and API clients)
	BuildFunc func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error)
}

// createClassificationNodeToken constructs an ACL token for an Azure DevOps
// classification node (Area or Iteration).
func createClassificationNodeToken(ctx context.Context, clients *client.AggregatedClient, projectID string, path string, structureGroup workitemtracking.TreeStructureGroup) (string, error) {
	const aclClassificationNodeTokenPrefix = "vstfs:///Classification/Node/"

	// Get the root ClassificationNode
	rootClassificationNode, err := clients.WorkItemTrackingClient.GetClassificationNode(ctx, workitemtracking.GetClassificationNodeArgs{
		Project:        &projectID,
		StructureGroup: &structureGroup,
		Depth:          converter.Int(1),
	})
	if err != nil {
		return "", fmt.Errorf("error getting root classification node: %w", err)
	}

	/*
	 * Token format
	 * Root Node: vstfs:///Classification/Node/<NodeIdentifier>"
	 * 1st child: vstfs:///Classification/Node/<NodeIdentifier>:vstfs:///Classification/Node/<NodeIdentifier>
	 */
	aclToken := aclClassificationNodeTokenPrefix + rootClassificationNode.Identifier.String()

	if path != "" {
		path = strings.TrimLeft(strings.TrimSpace(path), "/")
		if path != "" && (rootClassificationNode.HasChildren == nil || !*rootClassificationNode.HasChildren) {
			return "", fmt.Errorf("a path was specified but the root classification node has no children")
		} else if path != "" {
			// Get the id for each classification in the provided path
			// We do this by querying each path element
			// 0: foo
			// 1: foo/bar
			// 2: foo/bar/baz
			pathSegments := strings.Split(path, "/")
			var pathElem []string

			// Filter out empty segments
			for _, elem := range pathSegments {
				if len(elem) > 0 {
					pathElem = append(pathElem, elem)
				}
			}

			for i := range pathElem {
				pathItem := strings.Join(pathElem[:i+1], "/")
				node, err := clients.WorkItemTrackingClient.GetClassificationNode(ctx, workitemtracking.GetClassificationNodeArgs{
					Project:        &projectID,
					Path:           &pathItem,
					StructureGroup: &structureGroup,
					Depth:          converter.Int(1),
				})
				if err != nil {
					return "", fmt.Errorf("error getting classification node: %w", err)
				}

				aclToken = aclToken + ":" + aclClassificationNodeTokenPrefix + node.Identifier.String()
			}
		}
	}

	return aclToken, nil
}

// getQueryIDsFromPath resolves a path string to a list of query/folder IDs.
func getQueryIDsFromPath(ctx context.Context, clients *client.AggregatedClient, projectID string, path string) ([]string, error) {
	path = strings.TrimSpace(path)

	// Parse path segments, filtering out empty strings
	var pathItems []string
	for _, segment := range strings.Split(path, "/") {
		if len(segment) > 0 {
			pathItems = append(pathItems, segment)
		}
	}

	// Start with "Shared Queries" folder
	qry, err := clients.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
		Project: &projectID,
		Query:   converter.String("Shared Queries"),
		Depth:   converter.Int(1),
	})
	if err != nil {
		return nil, fmt.Errorf("error getting Shared Queries folder: %w", err)
	}

	ret := []string{qry.Id.String()}

	// Traverse path segments
	for _, segment := range pathItems {
		if qry.Children == nil || len(*qry.Children) == 0 {
			return nil, fmt.Errorf("unable to find query [%s] in folder [%s] because it has no children", segment, getQueryName(qry))
		}

		// Try to parse segment as UUID first, otherwise match by name
		segmentUUID, parseErr := uuid.Parse(segment)
		childIdx := -1

		for idx, child := range *qry.Children {
			if parseErr == nil && strings.EqualFold(segmentUUID.String(), child.Id.String()) {
				childIdx = idx
				break
			} else if child.Name != nil && strings.EqualFold(*child.Name, segment) {
				childIdx = idx
				break
			}
		}

		if childIdx < 0 {
			return nil, fmt.Errorf("unable to find query [%s] in folder [%s]", segment, getQueryName(qry))
		}

		// Get the child query/folder with depth 1
		qry, err = clients.WorkItemTrackingClient.GetQuery(ctx, workitemtracking.GetQueryArgs{
			Project: &projectID,
			Query:   converter.String((*qry.Children)[childIdx].Id.String()),
			Depth:   converter.Int(1),
		})
		if err != nil {
			return nil, fmt.Errorf("error getting query: %w", err)
		}

		ret = append(ret, qry.Id.String())
	}

	return ret, nil
}

// getQueryName returns the name of a query, falling back to its ID if name is not available.
func getQueryName(qry *workitemtracking.QueryHierarchyItem) string {
	if qry.Name != nil {
		return *qry.Name
	}
	return qry.Id.String()
}

// namespaceTokenTemplates is the registry of known security namespace token templates.
var namespaceTokenTemplates = map[utils.SecurityNamespaceID]TokenTemplate{
	// Git Repositories namespace
	// Token formats:
	// repoV2/project_id
	// repoV2/project_id/repository_id
	// repoV2/project_id/repository_id/ref_name (with ref_name segments after (refs/heads|tags) encoded in UTF-16LE hex)
	utils.SecurityNamespaceIDValues.GitRepositories: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"repository_id", "ref_name"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			if _, hasRef := identifiers["ref_name"]; hasRef {
				if _, hasRepo := identifiers["repository_id"]; !hasRepo {
					return "", fmt.Errorf("ref_name provided without repository_id; ref_name needs it's parent repository_id to build the token")
				}
			}
			if repoID, hasRepo := identifiers["repository_id"]; hasRepo {
				if refName, hasRef := identifiers["ref_name"]; hasRef {
					// split refName. The first 2 segments should stay as is, the rest need to be stringToUTF16LEHex
					segments := strings.Split(refName, "/")
					// skip the first two segments
					if len(segments) > 2 {
						for i := 2; i < len(segments); i++ {
							encoded, err := converter.EncodeUtf16HexString(segments[i])
							if err != nil {
								return "", fmt.Errorf("failed to encode segment '%s': %w", segments[i], err)
							}
							segments[i] = encoded
						}
					}
					// join back the segments
					refName = strings.Join(segments, "/")
					return fmt.Sprintf("repoV2/%s/%s/%s/", identifiers["project_id"], repoID, refName), nil
				}
				return fmt.Sprintf("repoV2/%s/%s", identifiers["project_id"], repoID), nil
			}
			return fmt.Sprintf("repoV2/%s", identifiers["project_id"]), nil
		},
	},
	// Project namespace
	// Token format: vstfs:///Classification/TeamProject/project_id
	utils.SecurityNamespaceIDValues.Project: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return fmt.Sprintf("$PROJECT:vstfs:///Classification/TeamProject/%s", identifiers["project_id"]), nil
		},
	},
	// Build namespace
	// Token formats:
	// project_id
	// project_id/path
	// project_id/path/definition_id
	// Note: When definition_id is provided, path will be fetched from the API
	utils.SecurityNamespaceIDValues.Build: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"path", "definition_id"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			projectID := identifiers["project_id"]
			path, hasPath := identifiers["path"]
			definitionID, hasDefinitionID := identifiers["definition_id"]

			// If definition_id is provided, fetch the definition to get its path and ID
			if hasDefinitionID {
				defIDInt, err := strconv.Atoi(definitionID)
				if err != nil {
					return "", fmt.Errorf("invalid definition_id: %w", err)
				}

				definition, err := clients.BuildClient.GetDefinition(ctx, build.GetDefinitionArgs{
					Project:      converter.String(projectID),
					DefinitionId: converter.Int(defIDInt),
				})
				if err != nil {
					return "", fmt.Errorf("error getting build definition: %w", err)
				}

				// Use the definition path if it's not root
				if definition.Path != nil && *definition.Path != "\\" {
					transformedPath := strings.Trim(strings.ReplaceAll(*definition.Path, "\\", "/"), "/")
					return fmt.Sprintf("%s/%s/%d", projectID, transformedPath, defIDInt), nil
				}
				return fmt.Sprintf("%s/%d", projectID, defIDInt), nil
			} else {
				if hasPath {
					// Remove leading/trailing slashes and convert backslashes to forward slashes
					transformedPath := strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/")
					return fmt.Sprintf("%s/%s", projectID, transformedPath), nil
				}
			}
			return projectID, nil
		},
	},
	// Service Endpoints namespace
	// Token formats:
	// endpoints/project_id
	// endpoints/project_id/service_endpoint_id
	utils.SecurityNamespaceIDValues.ServiceEndpoints: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"service_endpoint_id"},
		BuildFunc:           serviceEndpointsToken,
	},
	// CSS namespace (Areas)
	// Note: Requires API calls to resolve path to node identifiers
	utils.SecurityNamespaceIDValues.CSS: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"path"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			projectID := identifiers["project_id"]
			path := identifiers["path"]
			return createClassificationNodeToken(ctx, clients, projectID, path, workitemtracking.TreeStructureGroupValues.Areas)
		},
	},
	// Iteration namespace
	// Note: Requires API calls to resolve path to node identifiers
	utils.SecurityNamespaceIDValues.Iteration: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"path"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			projectID := identifiers["project_id"]
			path := identifiers["path"]
			return createClassificationNodeToken(ctx, clients, projectID, path, workitemtracking.TreeStructureGroupValues.Iterations)
		},
	},
	// Tagging namespace
	utils.SecurityNamespaceIDValues.Tagging: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"project_id"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			if projectID, hasProject := identifiers["project_id"]; hasProject {
				return fmt.Sprintf("/%s", projectID), nil
			}
			return "", nil
		},
	},
	// Service Hooks namespace
	utils.SecurityNamespaceIDValues.ServiceHooks: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"project_id"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			if projectID, hasProject := identifiers["project_id"]; hasProject {
				return fmt.Sprintf("PublisherSecurity/%s", projectID), nil
			}
			return "PublisherSecurity", nil
		},
	},
	// Work Item Query Folders namespace
	// Note: Requires API calls to resolve path to query IDs
	utils.SecurityNamespaceIDValues.WorkItemQueryFolders: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{"path"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			projectID := identifiers["project_id"]
			aclToken := fmt.Sprintf("$/%s", projectID)

			if path, hasPath := identifiers["path"]; hasPath && path != "" {
				idList, err := getQueryIDsFromPath(ctx, clients, projectID, path)
				if err != nil {
					return "", err
				}
				aclToken = fmt.Sprintf("%s/%s", aclToken, strings.Join(idList, "/"))
			}

			return aclToken, nil
		},
	},
	// Analytics namespace
	utils.SecurityNamespaceIDValues.Analytics: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return fmt.Sprintf("$/%s", identifiers["project_id"]), nil
		},
	},
	// AnalyticsViews namespace
	utils.SecurityNamespaceIDValues.AnalyticsViews: {
		RequiredIdentifiers: []string{"project_id"},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return fmt.Sprintf("$/Shared/%s", identifiers["project_id"]), nil
		},
	},
	// Collection namespace
	utils.SecurityNamespaceIDValues.Collection: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return "NAMESPACE:", nil
		},
	},
	// Process namespace
	utils.SecurityNamespaceIDValues.Process: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{"workitem_template_id", "process_id"},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			// if process_id is given but not workitem_template_id, throw an error
			if _, hasProcess := identifiers["process_id"]; hasProcess {
				if _, hasTemplate := identifiers["workitem_template_id"]; !hasTemplate {
					return "", fmt.Errorf("process_id provided without workitem_template_id; process_id needs it's parent workitem_template_id to build the token")
				}
			}
			if templateID, hasTemplate := identifiers["workitem_template_id"]; hasTemplate {
				if processID, hasProcess := identifiers["process_id"]; hasProcess {
					return fmt.Sprintf("$PROCESS:%s:%s:", processID, templateID), nil
				}
				return fmt.Sprintf("$PROCESS:%s:", templateID), nil
			}
			return "$PROCESS:", nil
		},
	},
	// AuditLog namespace
	utils.SecurityNamespaceIDValues.AuditLog: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return "AllPermissions", nil
		},
	},
	// BuildAdministration namespace
	utils.SecurityNamespaceIDValues.BuildAdministration: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return "BuildPrivileges", nil
		},
	},
	// Server namespace
	utils.SecurityNamespaceIDValues.Server: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return "FrameworkGlobalSecurity", nil
		},
	},
	// VersionControlPrivileges namespace
	utils.SecurityNamespaceIDValues.VersionControlPrivileges: {
		RequiredIdentifiers: []string{},
		OptionalIdentifiers: []string{},
		BuildFunc: func(ctx context.Context, identifiers map[string]string, clients *client.AggregatedClient) (string, error) {
			return "Global", nil
		},
	},
}
