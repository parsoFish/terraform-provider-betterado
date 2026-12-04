package wiki

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ImportState accepts either the wiki ID (a UUID) or "<project>/<wiki name>",
// where project is the project ID or name. Read fills in every other attribute.
func (r *WikiResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)

	project, name, composite := strings.Cut(id, "/")
	if !composite {
		if _, err := uuid.Parse(id); err != nil {
			resp.Diagnostics.AddError(
				"Invalid import ID",
				fmt.Sprintf("Expected a wiki ID (UUID) or \"<project>/<wiki name>\", got %q.", req.ID),
			)
			return
		}
		resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
		return
	}

	if project == "" || name == "" || strings.Contains(name, "/") {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			fmt.Sprintf("Expected \"<project>/<wiki name>\", got %q.", req.ID),
		)
		return
	}

	wikiResp, err := r.client.WikiClient.GetWiki(r.client.Ctx, azwiki.GetWikiArgs{
		Project:        converter.String(project),
		WikiIdentifier: converter.String(name),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Wiki not found", fmt.Sprintf("No wiki %q in project %q.", name, project))
			return
		}
		resp.Diagnostics.AddError("Error reading wiki for import", err.Error())
		return
	}
	if wikiResp == nil || wikiResp.Id == nil {
		resp.Diagnostics.AddError("Error reading wiki for import", "the API returned no wiki ID")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), wikiResp.Id.String())...)
}
