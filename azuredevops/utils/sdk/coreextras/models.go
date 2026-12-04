package coreextras

// ProjectSettings is the project-scoped settings singleton served at
// {project}/_apis/ProjectSettings/Project.
type ProjectSettings struct {
	// AdminMessage is the message administrators show to everyone in the project.
	AdminMessage *string `json:"adminMessage,omitempty"`
}
