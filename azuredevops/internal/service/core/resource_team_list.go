package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamListPageSize is how many teams one call of the project's team list asks for.
const teamListPageSize = 1000

// errTeamNotListed means the project's team list does not hold the team. The
// list is the authority on whether a team exists and what it is called: a GET
// by id can keep answering with a deleted team, or with a team's previous name
// and description, for minutes after the change.
var errTeamNotListed = errors.New("the team is not in the project's team list")

// findListedTeam returns the entry of teamID in the team list of projectID, or
// errTeamNotListed when the list does not hold it.
func findListedTeam(ctx context.Context, clients *client.AggregatedClient, projectID, teamID string) (*adocore.WebApiTeam, error) {
	for skip := 0; ; skip += teamListPageSize {
		page, err := clients.CoreClient.GetTeams(ctx, adocore.GetTeamsArgs{
			ProjectId:      converter.String(projectID),
			Mine:           converter.Bool(false),
			Top:            converter.Int(teamListPageSize),
			Skip:           converter.Int(skip),
			ExpandIdentity: converter.Bool(false),
		})
		if err != nil {
			return nil, fmt.Errorf("listing the teams of project %s: %w", projectID, err)
		}
		if page == nil {
			break
		}
		for i := range *page {
			if listed := &(*page)[i]; listed.Id != nil && strings.EqualFold(listed.Id.String(), teamID) {
				return listed, nil
			}
		}
		if len(*page) < teamListPageSize {
			break
		}
	}
	return nil, fmt.Errorf("team %s in project %s: %w", teamID, projectID, errTeamNotListed)
}

// listedTeamNameAndDescription returns the name and description of a listed
// team: an omitted description is the empty string.
func listedTeamNameAndDescription(listed *adocore.WebApiTeam) (name, description types.String) {
	name = types.StringPointerValue(listed.Name)
	description = types.StringValue("")
	if listed.Description != nil {
		description = types.StringValue(*listed.Description)
	}
	return name, description
}

// applyListedTeam sets the name and description of model from a listed team.
func applyListedTeam(model *teamModel, listed *adocore.WebApiTeam) {
	model.Name, model.Description = listedTeamNameAndDescription(listed)
}
