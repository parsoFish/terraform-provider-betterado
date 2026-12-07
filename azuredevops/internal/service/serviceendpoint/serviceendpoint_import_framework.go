package serviceendpoint

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// parseServiceEndpointImportID splits "<project>/<endpoint id>" into its two
// parts. The project may be a project ID or a project name; the endpoint
// segment must be a UUID.
func parseServiceEndpointImportID(id string) (project, endpointID string, err error) {
	project, endpointID, ok := strings.Cut(strings.TrimSpace(id), "/")
	if !ok || project == "" || endpointID == "" || strings.Contains(endpointID, "/") {
		return "", "", fmt.Errorf("unexpected import ID %q, expected <project_id>/<service_endpoint_id>", id)
	}
	parsed, parseErr := uuid.Parse(endpointID)
	if parseErr != nil {
		return "", "", fmt.Errorf("the service endpoint ID %q in import ID %q is not a UUID", endpointID, id)
	}
	return project, parsed.String(), nil
}

// resolveImportProjectID returns the project's ID: a UUID is used as given, a
// name is looked up so that project_id in state is always the ID.
func resolveImportProjectID(ctx context.Context, c *client.AggregatedClient, project string) (string, error) {
	if parsed, err := uuid.Parse(project); err == nil {
		return parsed.String(), nil
	}
	if c == nil || c.CoreClient == nil {
		return "", fmt.Errorf("cannot resolve project %q: the provider has not been configured", project)
	}
	p, err := c.CoreClient.GetProject(ctx, core.GetProjectArgs{
		ProjectId:           converter.String(project),
		IncludeCapabilities: converter.Bool(false),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		return "", fmt.Errorf("looking up project %q: %w", project, err)
	}
	if p == nil || p.Id == nil {
		return "", fmt.Errorf("the API returned no ID for project %q", project)
	}
	return p.Id.String(), nil
}

// importServiceEndpointState implements ImportState for the typed service
// endpoint resources. It records project_id and id, plus the given string
// attributes the API never returns (a secret, or an attribute whose schema
// default is the empty string), so the Read that follows leaves a plan
// without a spurious diff. Read fills in every other attribute.
func importServiceEndpointState(
	ctx context.Context,
	c *client.AggregatedClient,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
	unreadableDefaults map[string]string,
) {
	project, endpointID, err := parseServiceEndpointImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	projectID, err := resolveImportProjectID(ctx, c, project)
	if err != nil {
		resp.Diagnostics.AddError("Error resolving project for import", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), endpointID)...)
	for attr, value := range unreadableDefaults {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attr), value)...)
	}
}
