package core

// project_info.go — the read-only facts of a project that the betterado_project
// resource and data source both expose: lifecycle state, revision, last update
// time, default team, portal URL and the default team's image URL.

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// projectListPageSize is the page size used when the project list is walked to
// find a project's default team image URL.
const projectListPageSize = 100

// webLinkName is the key of the portal link in a project's _links.
const webLinkName = "web"

// projectInfo holds the values a project read contributes beyond the attributes
// the resource manages. A value the service omits is null, except abbreviation,
// which is the empty string.
type projectInfo struct {
	Abbreviation        types.String
	State               types.String
	Revision            types.Int64
	LastUpdateTime      types.String
	DefaultTeamID       types.String
	DefaultTeamName     types.String
	WebURL              types.String
	DefaultTeamImageURL types.String
}

// newProjectInfo derives the read-only values from a project returned by GetProject
// and the default team image URL found separately (the single-project route does not
// return it).
func newProjectInfo(project *adocore.TeamProject, imageURL types.String) projectInfo {
	info := projectInfo{
		Abbreviation:        types.StringValue(""),
		State:               types.StringNull(),
		Revision:            types.Int64Null(),
		LastUpdateTime:      types.StringNull(),
		DefaultTeamID:       types.StringNull(),
		DefaultTeamName:     types.StringNull(),
		WebURL:              projectWebURL(project.Links),
		DefaultTeamImageURL: imageURL,
	}
	if project.Abbreviation != nil {
		info.Abbreviation = types.StringValue(*project.Abbreviation)
	}
	if project.State != nil {
		info.State = types.StringValue(string(*project.State))
	}
	if project.Revision != nil {
		info.Revision = types.Int64Value(int64(*project.Revision))
	}
	if project.LastUpdateTime != nil {
		info.LastUpdateTime = types.StringValue(project.LastUpdateTime.Time.UTC().Format(time.RFC3339Nano))
	}
	if team := project.DefaultTeam; team != nil {
		if team.Id != nil {
			info.DefaultTeamID = types.StringValue(team.Id.String())
		}
		if team.Name != nil {
			info.DefaultTeamName = types.StringValue(*team.Name)
		}
	}
	return info
}

// projectWebURL returns the portal URL from a project's _links ({"web": {"href": ...}}),
// or null when the links carry none.
func projectWebURL(links interface{}) types.String {
	linkMap, ok := links.(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	web, ok := linkMap[webLinkName].(map[string]interface{})
	if !ok {
		return types.StringNull()
	}
	href, ok := web["href"].(string)
	if !ok || href == "" {
		return types.StringNull()
	}
	return types.StringValue(href)
}

// readProjectInfo builds the read-only values for a project, looking up the default
// team image URL through the project list (GetProject does not return it).
func readProjectInfo(ctx context.Context, clients *client.AggregatedClient, project *adocore.TeamProject) (projectInfo, error) {
	imageURL := types.StringNull()
	if project.Id != nil {
		found, err := getDefaultTeamImageURL(ctx, clients, *project.Id)
		if err != nil {
			return projectInfo{}, err
		}
		imageURL = found
	}
	return newProjectInfo(project, imageURL), nil
}

// getDefaultTeamImageURL walks the project list with getDefaultTeamImageUrl=true until
// it finds the project, and returns its default team image URL. It returns null when
// the project is not in the list (it is not well formed) or has no image URL.
func getDefaultTeamImageURL(ctx context.Context, clients *client.AggregatedClient, projectID uuid.UUID) (types.String, error) {
	args := adocore.GetProjectsArgs{
		Top:                    converter.Int(projectListPageSize),
		GetDefaultTeamImageUrl: converter.Bool(true),
	}
	for {
		page, err := clients.CoreClient.GetProjects(ctx, args)
		if err != nil {
			return types.StringNull(), fmt.Errorf("listing projects for the default team image URL: %w", err)
		}
		for _, ref := range page.Value {
			if ref.Id == nil || *ref.Id != projectID {
				continue
			}
			if ref.DefaultTeamImageUrl == nil {
				return types.StringNull(), nil
			}
			return types.StringValue(*ref.DefaultTeamImageUrl), nil
		}
		if page.ContinuationToken == "" {
			return types.StringNull(), nil
		}
		token, err := strconv.Atoi(page.ContinuationToken)
		if err != nil {
			return types.StringNull(), fmt.Errorf("project list continuation token %q: %w", page.ContinuationToken, err)
		}
		args.ContinuationToken = &token
	}
}
