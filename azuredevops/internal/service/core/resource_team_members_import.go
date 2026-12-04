package core

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var teamMembersImportUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// parseTeamMembersImportID splits "<project_id>/<team_id>", the resource's own
// id, into its two UUIDs.
func parseTeamMembersImportID(id string) (projectID, teamID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || !teamMembersImportUUID.MatchString(parts[0]) || !teamMembersImportUUID.MatchString(parts[1]) {
		return "", "", fmt.Errorf("invalid import id %q: expected <project_id>/<team_id>, both UUIDs", id)
	}
	return parts[0], parts[1], nil
}

// ImportState adopts the current members of an existing team. The import id is
// "<project_id>/<team_id>". The resource is imported in "add" mode with every
// member the team has now in `members`; a configuration that lists fewer
// members plans their removal, and one that lists more plans their addition.
func (r *TeamMembersResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, teamID, err := parseTeamMembersImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}

	team, err := r.getTeam(ctx, teamMembersModel{ProjectID: types.StringValue(projectID), TeamID: types.StringValue(teamID)})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Team not found", fmt.Sprintf("team %s in project %s does not exist", teamID, projectID))
			return
		}
		resp.Diagnostics.AddError("reading team", err.Error())
		return
	}

	reported, err := r.readMembers(ctx, team)
	if err != nil {
		resp.Diagnostics.AddError("reading members", err.Error())
		return
	}
	membersVal, diags := types.SetValueFrom(ctx, types.StringType, reported)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), team.ProjectId.String()+"/"+team.Id.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), team.ProjectId.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team_id"), team.Id.String())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("mode"), "add")...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("members"), membersVal)...)
}

// readMembers returns the sorted subject descriptors of every member the
// service reports for the team.
func (r *TeamMembersResource) readMembers(_ context.Context, team *adocore.WebApiTeam) ([]string, error) {
	set, err := getTeamMembers(r.client, team)
	if err != nil {
		return nil, err
	}
	reported := make([]string, 0, set.Len())
	for _, m := range set.List() {
		reported = append(reported, m.(string))
	}
	sort.Strings(reported)
	return reported, nil
}

// settleMembers waits until the service's membership reads show what was
// written (see settleTeamMembersAfterWrite).
func (r *TeamMembersResource) settleMembers(ctx context.Context, team *adocore.WebApiTeam, want []string, overwrite bool) error {
	cfg := r.converge
	if cfg == (teamConvergeConfig{}) {
		cfg = defaultTeamMembersConverge
	}
	return settleTeamMembersAfterWrite(ctx, func(ctx context.Context) ([]string, error) {
		return r.readMembers(ctx, team)
	}, want, overwrite, cfg)
}
