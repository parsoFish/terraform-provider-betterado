package release

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// sameProject reports whether two project_id values, each a UUID or a name, are one project. It asks the service only
// for a name, and only when the two are not equal as they are. planned may name a project that does not exist (yet);
// prior holds the definition, so failing to find that one is an error, not an answer.
func (r *releaseDefinitionFrameworkResource) sameProject(ctx context.Context, planned, prior string) (bool, error) {
	if strings.EqualFold(planned, prior) {
		return true, nil
	}
	plannedID, plannedErr := uuid.Parse(planned)
	priorID, priorErr := uuid.Parse(prior)
	if plannedErr == nil && priorErr == nil {
		return plannedID == priorID, nil
	}
	if plannedErr != nil {
		id, err := r.projectIDByName(ctx, planned)
		if utils.ResponseWasNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		plannedID = id
	}
	if priorErr != nil {
		id, err := r.projectIDByName(ctx, prior)
		if err != nil {
			return false, err
		}
		priorID = id
	}
	return plannedID == priorID, nil
}

// projectIDByName resolves a project name to the project's ID.
func (r *releaseDefinitionFrameworkResource) projectIDByName(ctx context.Context, name string) (uuid.UUID, error) {
	if r.client == nil || r.client.CoreClient == nil {
		return uuid.Nil, fmt.Errorf("looking up project %q: the provider client is not configured", name)
	}
	project, err := r.client.CoreClient.GetProject(ctx, core.GetProjectArgs{ProjectId: &name})
	if err != nil {
		return uuid.Nil, fmt.Errorf("looking up project %q: %w", name, err)
	}
	if project == nil || project.Id == nil {
		return uuid.Nil, fmt.Errorf("project %q was not found", name)
	}
	return *project.Id, nil
}

// releaseDefinitionProjectOf reads project_id from a raw plan or state; ok is false when it is not known.
func releaseDefinitionProjectOf(raw tftypes.Value) (project string, ok bool) {
	var attrs map[string]tftypes.Value
	if err := raw.As(&attrs); err != nil {
		return "", false
	}
	v := attrs["project_id"]
	if v.IsNull() || !v.IsKnown() || v.As(&project) != nil {
		return "", false
	}
	return project, true
}

// releaseDefinitionWithProject returns raw with another project_id.
func releaseDefinitionWithProject(raw tftypes.Value, project string) tftypes.Value {
	var attrs map[string]tftypes.Value
	if err := raw.As(&attrs); err != nil {
		return raw
	}
	out := make(map[string]tftypes.Value, len(attrs))
	for name, v := range attrs {
		out[name] = v
	}
	out["project_id"] = tftypes.NewValue(tftypes.String, project)
	return tftypes.NewValue(raw.Type(), out)
}
