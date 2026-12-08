package permissions

// classification_permissions.go is what the area and iteration permissions share: both hang on a
// classification node of the work item tracking tree, whose token is derived from a live lookup of the
// node, and differ only in the tree, the namespace and the words.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// classificationPermissionsKind says which classification tree a permissions type is on.
type classificationPermissionsKind struct {
	// Noun is "area" or "iteration"; the type is betterado_<noun>_permissions.
	Noun string
	// Description and DataDescription are the schema descriptions of the resource and the data source.
	Description, DataDescription string
	Namespace                    securityhelper.SecurityNamespaceID
	Tree                         workitemtracking.TreeStructureGroup
}

// classificationPermissionsPathPattern accepts an empty path or one with something in it.
var classificationPermissionsPathPattern = regexp.MustCompile(`^$|\S`)

// classificationPermissionsNotFound reports that an error says the classification node (or the ACL of its
// token) no longer exists.
func classificationPermissionsNotFound(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, securityhelper.ErrClassificationNodeNotFound) {
		return true
	}
	var wrapped azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return utils.ResponseWasNotFound(wrapped)
	}
	return false
}

// newClassificationPermissionsNamespace builds the security namespace for the token of a classification
// node (the root node of the project when path is empty). The token is derived from a live lookup, so a
// node that was deleted outside Terraform surfaces as an error classificationPermissionsNotFound recognises.
func newClassificationPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, kind classificationPermissionsKind, projectID, path string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		c,
		kind.Namespace,
		func(clients *client.AggregatedClient) (string, error) {
			return securityhelper.CreateClassificationNodeSecurityToken(ctx, clients.WorkItemTrackingClient, kind.Tree, projectID, path)
		},
	)
}

// classificationPermissionsSpec is the spec of the permissions on one classification tree.
func classificationPermissionsSpec(kind classificationPermissionsKind) aclPermissionsSpec {
	return aclPermissionsSpec{
		TypeSuffix:      kind.Noun + "_permissions",
		Description:     kind.Description,
		DataDescription: kind.DataDescription,
		Words: aclWords{
			On: "this " + kind.Noun, Of: "this " + kind.Noun, Parent: kind.Noun,
			DataOf: "the " + kind.Noun, DataNull: "the " + kind.Noun, DataSetOn: "the " + kind.Noun,
		},
		Scope: []aclScope{
			aclProjectIDScope(true, "The ID of the project."),
			{
				Name: "path",
				Attribute: schema.StringAttribute{
					Optional:      true,
					Computed:      true,
					Default:       ppStaticStringDefault(""),
					Description:   "The " + kind.Noun + " path the permissions apply to. Without it the project's root " + kind.Noun + " is used.",
					PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
					Validators: []validator.String{
						stringvalidator.RegexMatches(classificationPermissionsPathPattern, "must not consist entirely of whitespace"),
					},
				},
				DataAttribute: datasourceschema.StringAttribute{
					Optional:    true,
					Description: "The " + kind.Noun + " path to read. Without it the project's root " + kind.Noun + " is read.",
					Validators: []validator.String{
						stringvalidator.RegexMatches(classificationPermissionsPathPattern, "must not consist entirely of whitespace"),
					},
				},
			},
		},
		Namespace: func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error) {
			return newClassificationPermissionsNamespace(ctx, c, kind, scope["project_id"], scope["path"])
		},
		Gone:    classificationPermissionsNotFound,
		ACEGone: classificationPermissionsNotFound,
		Absent:  aclAbsentKeepsNotSet,
		Wait:    aclWaitIgnoresACL,
		ParseImport: func(id string) (aclImportID, error) {
			projectID, path, principal, err := parseClassificationPermissionsImportID(kind.Noun, id)
			if err != nil {
				return aclImportID{}, err
			}
			return aclImportID{Scope: map[string]string{"project_id": projectID, "path": path}, Principal: principal}, nil
		},
	}
}

// parseClassificationPermissionsImportID splits "<project id>/<principal>" or
// "<project id>/<path>/<principal>": the path holds slashes, so the project is the first segment and the
// principal the last.
func parseClassificationPermissionsImportID(noun, id string) (projectID, path, principal string, err error) {
	segments := strings.Split(id, "/")
	if len(segments) < 2 {
		return "", "", "", fmt.Errorf("import ID %q must be \"<project id>/<principal>\" or \"<project id>/<%s path>/<principal>\"", id, noun)
	}
	projectID = segments[0]
	principal = segments[len(segments)-1]
	path = strings.Join(segments[1:len(segments)-1], "/")
	if !permissionsUUIDRegex.MatchString(projectID) {
		return "", "", "", fmt.Errorf("import ID %q: the first segment %q is not a project ID (UUID)", id, projectID)
	}
	if !aclPermissionsNotBlankRegex.MatchString(principal) {
		return "", "", "", fmt.Errorf("import ID %q: the principal (last segment) is empty", id)
	}
	return projectID, path, principal, nil
}
