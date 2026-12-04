package testutils

import (
	"context"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

// poolProbeAPI is the poolAPI plus the two calls the probe's strategies need.
type poolProbeAPI interface {
	poolAPI
	// RestoreOnly restores the project as wellFormed without renaming it.
	RestoreOnly(ctx context.Context, id uuid.UUID) error
	// RenameProject renames a project that is already wellFormed.
	RenameProject(ctx context.Context, id uuid.UUID, name string) error
}

var _ poolProbeAPI = (*sdkPoolAPI)(nil)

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
