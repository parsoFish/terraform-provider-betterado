package releasereads

import "github.com/google/uuid"

// GetArtifactTypesArgs are the arguments of GetArtifactTypes.
type GetArtifactTypesArgs struct {
	// (required) Project ID or project name.
	Project *string
}

// GetReleaseChangesArgs are the arguments of GetReleaseChanges.
type GetReleaseChangesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (required) Id of the release.
	ReleaseID *int
	// (optional) Id of the release to compare with; unset compares with the previous release.
	BaseReleaseID *int
	// (optional) Maximum number of changes to return.
	Top *int
	// (optional) Restrict the changes to one artifact alias.
	ArtifactAlias *string
}

// ListEnvironmentTemplatesArgs are the arguments of ListEnvironmentTemplates.
type ListEnvironmentTemplatesArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (optional) List deleted templates instead of live ones.
	IsDeleted *bool
}

// GetDefinitionEnvironmentsArgs are the arguments of GetDefinitionEnvironments.
// At least one of TaskGroupID and PropertyFilters is required by the service.
type GetDefinitionEnvironmentsArgs struct {
	// (required) Project ID or project name.
	Project *string
	// (optional) Id of a task group used by the environments.
	TaskGroupID *uuid.UUID
	// (optional) Property names the environments must carry.
	PropertyFilters *[]string
}
