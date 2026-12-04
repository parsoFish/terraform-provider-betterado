package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamsListRequest is what the betterado_teams data source asks the team list
// routes for. An empty ProjectID asks the organisation-wide route.
type teamsListRequest struct {
	ProjectID string
	Mine      bool
	// Top bounds the number of teams returned; nil reads every page.
	Top  *int
	Skip int
}

// listTeamsForDataSource reads the teams of one project (GetTeams), or of the
// whole organisation in a single route (GetAllTeams) when no project is given.
// It pages until a short page, or until Top teams have been read, so a project
// with more teams than one page holds is not truncated.
func listTeamsForDataSource(clients *client.AggregatedClient, req teamsListRequest) ([]adocore.WebApiTeam, error) {
	teams := []adocore.WebApiTeam{}
	skip := req.Skip
	for {
		pageSize := teamListPageSize
		if req.Top != nil {
			remaining := *req.Top - len(teams)
			if remaining <= 0 {
				break
			}
			pageSize = min(pageSize, remaining)
		}

		page, err := listTeamsDataSourcePage(clients, req, pageSize, skip)
		if err != nil {
			return nil, err
		}
		teams = append(teams, page...)
		if len(page) < pageSize {
			break
		}
		skip += len(page)
	}
	return teams, nil
}

// listTeamsDataSourcePage reads one page of the project or organisation list.
func listTeamsDataSourcePage(clients *client.AggregatedClient, req teamsListRequest, top, skip int) ([]adocore.WebApiTeam, error) {
	var (
		page  *[]adocore.WebApiTeam
		err   error
		scope = "the organisation"
	)
	if req.ProjectID == "" {
		page, err = clients.CoreClient.GetAllTeams(clients.Ctx, adocore.GetAllTeamsArgs{
			Mine:           converter.Bool(req.Mine),
			Top:            converter.Int(top),
			Skip:           converter.Int(skip),
			ExpandIdentity: converter.Bool(true),
		})
	} else {
		scope = "project " + req.ProjectID
		page, err = clients.CoreClient.GetTeams(clients.Ctx, adocore.GetTeamsArgs{
			ProjectId:      converter.String(req.ProjectID),
			Mine:           converter.Bool(req.Mine),
			Top:            converter.Int(top),
			Skip:           converter.Int(skip),
			ExpandIdentity: converter.Bool(true),
		})
	}
	if err != nil {
		return nil, fmt.Errorf("listing the teams of %s: %w", scope, err)
	}
	if page == nil {
		return nil, nil
	}
	return *page, nil
}

// flattenTeamsDataSourceItem builds the state element of one listed team.
// descriptor is the graph subject descriptor, read per team. A value the
// service did not return is null; id, project_id, name and description keep
// the empty string they have always had.
func flattenTeamsDataSourceItem(ctx context.Context, team *adocore.WebApiTeam, descriptor string, members, administrators []string) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	membersVal, d := types.SetValueFrom(ctx, types.StringType, members)
	diags.Append(d...)
	adminsVal, d := types.SetValueFrom(ctx, types.StringType, administrators)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(teamItemAttrTypes), diags
	}

	item := teamItemObject{
		ID:             types.StringValue(""),
		ProjectID:      types.StringValue(""),
		Name:           types.StringValue(""),
		Description:    types.StringValue(""),
		Descriptor:     types.StringValue(descriptor),
		Members:        membersVal,
		Administrators: adminsVal,
	}
	if team.Id != nil {
		item.ID = types.StringValue(team.Id.String())
	}
	if team.ProjectId != nil {
		item.ProjectID = types.StringValue(team.ProjectId.String())
	}
	if team.Name != nil {
		item.Name = types.StringValue(*team.Name)
	}
	if team.Description != nil {
		item.Description = types.StringValue(*team.Description)
	}
	item.ProjectName, item.IdentityURL, item.IdentityDescriptor = flattenTeamIdentityFields(team)

	return types.ObjectValueFrom(ctx, teamItemAttrTypes, item)
}

// teamsDataSourceStrings returns the string elements of a schema.Set-like list.
func teamsDataSourceStrings(list []interface{}) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = v.(string)
	}
	return out
}
