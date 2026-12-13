package permissions

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// buildDefinitionPermissionsToken derives the ACL token of a build definition from the
// definition itself (its folder is part of the token). The error of a failed lookup is
// returned as the SDK gave it, so callers can tell "the definition is gone" from a
// failure with utils.ResponseWasNotFound.
func buildDefinitionPermissionsToken(ctx context.Context, c *client.AggregatedClient, projectID, buildDefinitionID string) (string, error) {
	definitionID, err := strconv.Atoi(buildDefinitionID)
	if err != nil {
		return "", fmt.Errorf("failed to parse build_definition_id %q as integer: %w", buildDefinitionID, err)
	}
	definition, err := c.BuildClient.GetDefinition(ctx, build.GetDefinitionArgs{
		Project:      converter.String(projectID),
		DefinitionId: converter.Int(definitionID),
	})
	if err != nil {
		return "", err
	}
	if definition == nil {
		return "", fmt.Errorf("build definition %d returned no data", definitionID)
	}
	if definition.Path != nil && *definition.Path != "\\" {
		return fmt.Sprintf("%s/%s/%d", projectID, transformPath(*definition.Path), definitionID), nil
	}
	return fmt.Sprintf("%s/%d", projectID, definitionID), nil
}

// waitForBuildDefinitionPermissionsToken is buildDefinitionPermissionsToken for a
// definition that was created a moment ago: the service can still answer 404 for it,
// so a 404 is retried until the timeout passes. Any other failure is returned at once.
func waitForBuildDefinitionPermissionsToken(ctx context.Context, c *client.AggregatedClient, projectID, buildDefinitionID string, timeout, interval time.Duration) (string, error) {
	token, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("build definition %s to be found", buildDefinitionID),
		Timeout:   timeout,
		Interval:  interval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (string, bool, error) {
		token, err := buildDefinitionPermissionsToken(ctx, c, projectID, buildDefinitionID)
		return token, err == nil, err
	})
	if err != nil {
		if retry.IsTimeout(err) && !retry.ContextEnded(err) {
			return "", retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("build definition %s was still not found after %s: %v", buildDefinitionID, t.Timeout, t.LastError)
			})
		}
		return "", err
	}
	return token, nil
}

// newBuildDefinitionPermissionsNamespace builds the Build security namespace for a token.
func newBuildDefinitionPermissionsNamespace(ctx context.Context, c *client.AggregatedClient, token string) (*securityhelper.SecurityNamespace, error) {
	return securityhelper.NewSecurityNamespace(
		ctx,
		c,
		securityhelper.SecurityNamespaceIDValues.Build,
		func(_ *client.AggregatedClient) (string, error) {
			return token, nil
		},
	)
}

// parseBuildDefinitionPermissionsID splits "<acl token>/<principal>" at the last
// slash (the token holds slashes) and takes the project and the build definition out
// of the token: "<project>/[<folder>/...]<definition id>".
func parseBuildDefinitionPermissionsID(id string) (projectID, buildDefinitionID, principal string, err error) {
	cut := strings.LastIndex(id, "/")
	if cut <= 0 || cut == len(id)-1 {
		return "", "", "", fmt.Errorf("import ID %q must be \"<acl token>/<principal>\"", id)
	}
	token, principal := id[:cut], id[cut+1:]
	segments := strings.Split(token, "/")
	if len(segments) < 2 {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must be \"<project id>/[<folder>/]<build definition id>\"", token, id)
	}
	projectID, buildDefinitionID = segments[0], segments[len(segments)-1]
	if !permissionsUUIDRegex.MatchString(projectID) {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must start with the project UUID", token, id)
	}
	if n, convErr := strconv.Atoi(buildDefinitionID); convErr != nil || n <= 0 {
		return "", "", "", fmt.Errorf("the token %q in import ID %q must end with the numeric build definition id", token, id)
	}
	return projectID, buildDefinitionID, principal, nil
}
