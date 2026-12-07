package permissions

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// errBuildFolderPermissionsFolderGone says the build folder the permissions hang on
// does not exist (any more).
var errBuildFolderPermissionsFolderGone = errors.New("build folder not found")

// buildFolderPermissionsRootPath is the path of a project's root build folder.
const buildFolderPermissionsRootPath = `\`

// buildFolderPermissionsToken is the ACL token of a build folder: the project for
// the root folder, "<project>/<folder path with forward slashes>" otherwise.
func buildFolderPermissionsToken(projectID, folderPath string) string {
	if tp := transformPath(folderPath); tp != "" {
		return fmt.Sprintf("%s/%s", projectID, tp)
	}
	return projectID
}

// buildFolderPermissionsPathFromToken is buildFolderPermissionsToken backwards: the
// folder path ("\" for the root, "\a\b" otherwise) and the project of an ACL token.
func buildFolderPermissionsPathFromToken(token string) (projectID, folderPath string, err error) {
	projectID, rest, _ := strings.Cut(token, "/")
	if _, err := uuid.Parse(projectID); err != nil {
		return "", "", fmt.Errorf("the project part of ACL token %q is not a UUID", token)
	}
	if rest == "" {
		return projectID, buildFolderPermissionsRootPath, nil
	}
	return projectID, `\` + strings.ReplaceAll(rest, "/", `\`), nil
}

// parseBuildFolderPermissionsID splits the resource ID "<token>/<principal>". The
// token holds slashes and the principal (a subject descriptor) holds none, so the ID
// is split at its last slash.
func parseBuildFolderPermissionsID(id string) (token, principal string, err error) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", fmt.Errorf("unexpected ID format (%q), expected: <acl token>/<principal descriptor>", id)
	}
	return id[:i], id[i+1:], nil
}

// buildFolderPermissionsSameFolder reports whether the folder path the service
// returned is the folder path that was asked for (letter case and the leading or
// trailing separator do not matter to the service).
func buildFolderPermissionsSameFolder(returned, asked string) bool {
	return strings.EqualFold(transformPath(returned), transformPath(asked))
}

// buildFolderPermissionsFolderPath finds the folder among what GetFolders returns
// (it lists the folder and the folders below it). It returns
// errBuildFolderPermissionsFolderGone when the folder is not among them.
func buildFolderPermissionsFolderPath(folders *[]build.Folder, projectID, folderPath string) (string, error) {
	if folders != nil {
		for _, f := range *folders {
			if f.Path != nil && buildFolderPermissionsSameFolder(*f.Path, folderPath) {
				return *f.Path, nil
			}
		}
	}
	return "", fmt.Errorf("%w (project=%s, path=%s)", errBuildFolderPermissionsFolderGone, projectID, folderPath)
}

// resolveBuildFolderPermissionsToken looks the folder up and returns its ACL token.
// A folder that does not exist yields errBuildFolderPermissionsFolderGone; any other
// failure is returned as it is.
func resolveBuildFolderPermissionsToken(ctx context.Context, c *client.AggregatedClient, projectID, folderPath string) (string, error) {
	folders, err := c.BuildClient.GetFolders(ctx, build.GetFoldersArgs{
		Project: converter.String(projectID),
		Path:    converter.String(folderPath),
	})
	if utils.ResponseWasNotFound(err) {
		return "", fmt.Errorf("%w (project=%s, path=%s)", errBuildFolderPermissionsFolderGone, projectID, folderPath)
	}
	if err != nil {
		return "", fmt.Errorf("failed to get build folder (project=%s, path=%s): %w", projectID, folderPath, err)
	}
	canonical, err := buildFolderPermissionsFolderPath(folders, projectID, folderPath)
	if err != nil {
		return "", err
	}
	return buildFolderPermissionsToken(projectID, canonical), nil
}

// newBuildFolderPermissionsNamespace builds the Build security namespace for the
// token of a build folder.
func newBuildFolderPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, projectID, folderPath string) (*securityhelper.SecurityNamespace, error) {
	token, err := resolveBuildFolderPermissionsToken(ctx, c, projectID, folderPath)
	if err != nil {
		return nil, err
	}
	return newBuildFolderPermissionsNamespaceForToken(c, token)
}

func newBuildFolderPermissionsNamespaceForToken(c *client.AggregatedClient, token string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		nil,
		c,
		securityhelper.SecurityNamespaceIDValues.Build,
		func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}
