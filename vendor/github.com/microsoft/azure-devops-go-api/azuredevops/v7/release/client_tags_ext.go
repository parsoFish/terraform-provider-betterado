// Additions to the vendored fork: the release definition tag routes the generated client does not have.

package release

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// releaseDefinitionTagsLocationID is the resource location of {project}/_apis/Release/definitions/{releaseDefinitionId}/tags/{*tag}.
const releaseDefinitionTagsLocationID = "3d21b4c8-c32e-45b2-a7cb-770a369012f4"

// releaseDefinitionTagsAPIVersion is the released version of the tag routes.
const releaseDefinitionTagsAPIVersion = "7.1"

// Arguments for the AddDefinitionTags function
type AddDefinitionTagsArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Id of the release definition.
	DefinitionId *int
	// (required) The tags to add.
	Tags *[]string
}

// Add tags to a release definition: a POST of the tag list to the collection route. Adding a tag the definition has is a no-op. Returns every tag of the definition.
func (client *ClientImpl) AddDefinitionTags(ctx context.Context, args AddDefinitionTagsArgs) (*[]string, error) {
	if args.Tags == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Tags"}
	}
	routeValues, err := releaseDefinitionTagRoute(args.Project, args.DefinitionId)
	if err != nil {
		return nil, err
	}
	body, marshalErr := json.Marshal(*args.Tags)
	if marshalErr != nil {
		return nil, marshalErr
	}
	locationId, _ := uuid.Parse(releaseDefinitionTagsLocationID)
	resp, err := client.Client.Send(ctx, http.MethodPost, locationId, releaseDefinitionTagsAPIVersion, routeValues, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []string
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the DeleteDefinitionTag function
type DeleteDefinitionTagArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Id of the release definition.
	DefinitionId *int
	// (required) The tag to remove.
	Tag *string
}

// Remove a tag from a release definition; removing a tag it does not have is a no-op. Returns the remaining tags.
func (client *ClientImpl) DeleteDefinitionTag(ctx context.Context, args DeleteDefinitionTagArgs) (*[]string, error) {
	if args.Tag == nil || *args.Tag == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Tag"}
	}
	routeValues, err := releaseDefinitionTagRoute(args.Project, args.DefinitionId)
	if err != nil {
		return nil, err
	}
	routeValues["tag"] = *args.Tag
	locationId, _ := uuid.Parse(releaseDefinitionTagsLocationID)
	resp, err := client.Client.Send(ctx, http.MethodDelete, locationId, releaseDefinitionTagsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []string
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetDefinitionTags function
type GetDefinitionTagsArgs struct {
	// (required) Project ID or project name
	Project *string
	// (required) Id of the release definition.
	DefinitionId *int
}

// Get the tags of a release definition. The definition itself does not carry them.
func (client *ClientImpl) GetDefinitionTags(ctx context.Context, args GetDefinitionTagsArgs) (*[]string, error) {
	routeValues, err := releaseDefinitionTagRoute(args.Project, args.DefinitionId)
	if err != nil {
		return nil, err
	}
	locationId, _ := uuid.Parse(releaseDefinitionTagsLocationID)
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, releaseDefinitionTagsAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var responseValue []string
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// releaseDefinitionTagRoute validates and builds the project and definition route values of the tag routes.
func releaseDefinitionTagRoute(project *string, definitionID *int) (map[string]string, error) {
	if project == nil || *project == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.Project"}
	}
	if definitionID == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.DefinitionId"}
	}
	return map[string]string{"project": *project, "releaseDefinitionId": strconv.Itoa(*definitionID)}, nil
}
