package testutils

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	poolListPageSize = 500
	// poolMaxListPages bounds the walk of the deleted-project list (the organisation
	// limit is 1000 projects) so a service that never ends the list cannot hang a test.
	poolMaxListPages = 50
)

// sdkPoolAPI is the poolAPI served by the organisation's core client.
type sdkPoolAPI struct {
	client *client.AggregatedClient
}

func (a *sdkPoolAPI) ListDeleted(ctx context.Context) ([]poolProject, error) {
	var out []poolProject
	var token *int
	for page := 0; page < poolMaxListPages; page++ {
		resp, err := a.client.CoreClient.GetProjects(ctx, core.GetProjectsArgs{
			StateFilter:       converter.ToPtr(core.ProjectStateValues.Deleted),
			Top:               converter.Int(poolListPageSize),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, ref := range resp.Value {
			if ref.Id == nil || ref.Name == nil {
				continue
			}
			project := poolProject{ID: *ref.Id, Name: *ref.Name}
			if ref.LastUpdateTime != nil {
				project.LastUpdate = ref.LastUpdateTime.Time
			}
			out = append(out, project)
		}
		if resp.ContinuationToken == "" {
			return out, nil
		}
		next, err := strconv.Atoi(resp.ContinuationToken)
		if err != nil {
			return nil, fmt.Errorf("continuation token %q: %w", resp.ContinuationToken, err)
		}
		token = &next
	}
	return nil, fmt.Errorf("the deleted-project list did not end after %d pages", poolMaxListPages)
}

// ListLive walks the list of wellFormed projects and keeps only those whose name is a
// standing or a fixture name: no other project's name leaves this function.
func (a *sdkPoolAPI) ListLive(ctx context.Context) (poolLiveProjects, error) {
	var out poolLiveProjects
	var token *int
	for page := 0; page < poolMaxListPages; page++ {
		resp, err := a.client.CoreClient.GetProjects(ctx, core.GetProjectsArgs{
			StateFilter:       converter.ToPtr(core.ProjectStateValues.WellFormed),
			Top:               converter.Int(poolListPageSize),
			ContinuationToken: token,
		})
		if err != nil {
			return poolLiveProjects{}, err
		}
		for _, ref := range resp.Value {
			out.Total++
			if ref.Id == nil || ref.Name == nil || !isPoolManagedName(*ref.Name) {
				continue
			}
			out.Managed = append(out.Managed, poolProject{ID: *ref.Id, Name: *ref.Name})
		}
		if resp.ContinuationToken == "" {
			return out, nil
		}
		next, err := strconv.Atoi(resp.ContinuationToken)
		if err != nil {
			return poolLiveProjects{}, fmt.Errorf("continuation token %q: %w", resp.ContinuationToken, err)
		}
		token = &next
	}
	return poolLiveProjects{}, fmt.Errorf("the live-project list did not end after %d pages", poolMaxListPages)
}

func (a *sdkPoolAPI) Restore(ctx context.Context, id uuid.UUID, name string) error {
	state := core.ProjectStateValues.WellFormed
	_, err := a.client.CoreClient.UpdateProject(ctx, core.UpdateProjectArgs{
		ProjectId:     &id,
		ProjectUpdate: &core.TeamProject{Name: &name, State: &state},
	})
	return err
}

func (a *sdkPoolAPI) Get(ctx context.Context, id uuid.UUID) (*poolProjectInfo, error) {
	identifier := id.String()
	project, err := a.client.CoreClient.GetProject(ctx, core.GetProjectArgs{
		ProjectId: &identifier,
		// capabilities are requested because the service omits the default team without them
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	info := &poolProjectInfo{}
	if project.Name != nil {
		info.Name = *project.Name
	}
	if project.State != nil {
		info.State = string(*project.State)
	}
	if team := project.DefaultTeam; team != nil {
		if team.Id != nil {
			info.DefaultTeamID = team.Id.String()
		}
		if team.Name != nil {
			info.DefaultTeamName = *team.Name
		}
	}
	return info, nil
}

func (a *sdkPoolAPI) RenameTeam(ctx context.Context, projectID uuid.UUID, teamID, name string) error {
	project := projectID.String()
	_, err := a.client.CoreClient.UpdateTeam(ctx, core.UpdateTeamArgs{
		ProjectId: &project,
		TeamId:    &teamID,
		TeamData:  &core.WebApiTeam{Name: &name},
	})
	return err
}

func (a *sdkPoolAPI) SoftDelete(ctx context.Context, id uuid.UUID) error {
	_, err := a.client.CoreClient.QueueDeleteProject(ctx, core.QueueDeleteProjectArgs{ProjectId: &id})
	return err
}

func (a *sdkPoolAPI) ListTeams(ctx context.Context, projectID uuid.UUID) ([]poolTeam, error) {
	project := projectID.String()
	var out []poolTeam
	for page := 0; page < poolMaxListPages; page++ {
		top, skip := poolListPageSize, page*poolListPageSize
		teams, err := a.client.CoreClient.GetTeams(ctx, core.GetTeamsArgs{ProjectId: &project, Top: &top, Skip: &skip})
		if err != nil {
			return nil, err
		}
		if teams == nil || len(*teams) == 0 {
			return out, nil
		}
		for _, team := range *teams {
			if team.Id == nil || team.Name == nil {
				continue
			}
			out = append(out, poolTeam{ID: team.Id.String(), Name: *team.Name})
		}
		if len(*teams) < top {
			return out, nil
		}
	}
	return nil, fmt.Errorf("the team list did not end after %d pages", poolMaxListPages)
}

func (a *sdkPoolAPI) RestoreOnly(ctx context.Context, id uuid.UUID) error {
	state := core.ProjectStateValues.WellFormed
	_, err := a.client.CoreClient.UpdateProject(ctx, core.UpdateProjectArgs{
		ProjectId:     &id,
		ProjectUpdate: &core.TeamProject{State: &state},
	})
	return err
}

func (a *sdkPoolAPI) RenameProject(ctx context.Context, id uuid.UUID, name string) error {
	_, err := a.client.CoreClient.UpdateProject(ctx, core.UpdateProjectArgs{
		ProjectId:     &id,
		ProjectUpdate: &core.TeamProject{Name: &name},
	})
	return err
}

// GroupNames lists the display names of the project's identity groups. They are named
// "[<project name>]\<group>" and follow a rename of the project only after a while.
func (a *sdkPoolAPI) GroupNames(ctx context.Context, projectID uuid.UUID) ([]string, error) {
	scope := projectID.String()
	groups, err := a.client.IdentityClient.ListGroups(ctx, identity.ListGroupsArgs{ScopeIds: &scope})
	if err != nil {
		return nil, err
	}
	if groups == nil {
		return nil, nil
	}
	out := make([]string, 0, len(*groups))
	for _, group := range *groups {
		if group.ProviderDisplayName != nil {
			out = append(out, *group.ProviderDisplayName)
		}
	}
	return out, nil
}
