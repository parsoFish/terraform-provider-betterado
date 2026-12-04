package serviceendpoint

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Shared write and read paths of the credentialed repository endpoints
// (betterado_serviceendpoint_python_download, _python_upload and
// _subversion): one project, one URL, one authorization scheme.
//
// Create and Update never read the endpoint back after the write: the state
// is built from the plan and from the write's own response, so the service's
// eventual consistency cannot hand the provider a stale object.

const (
	// seFeedRepoDefaultDescription is the description every one of these
	// resources defaults to.
	seFeedRepoDefaultDescription = "Managed by Terraform"

	seFeedRepoSchemeUsernamePassword = "UsernamePassword"
	seFeedRepoSchemeToken            = "Token"
)

// seFeedRepoEndpoint is the provider-side shape of one credentialed repository
// endpoint, independent of the resource that owns it.
type seFeedRepoEndpoint struct {
	Type        string
	Name        string
	Description string
	URL         string
	// Data holds the endpoint's non-secret data entries; nil when there are none.
	Data       map[string]string
	Scheme     string
	AuthParams map[string]string
}

// seFeedRepoBuild converts the provider-side shape to the SDK model.
func seFeedRepoBuild(e seFeedRepoEndpoint, projectID uuid.UUID) *serviceendpoint.ServiceEndpoint {
	params := make(map[string]string, len(e.AuthParams))
	for k, v := range e.AuthParams {
		params[k] = v
	}
	ep := &serviceendpoint.ServiceEndpoint{
		Name:        converter.String(e.Name),
		Owner:       converter.String("library"),
		Description: converter.String(e.Description),
		Type:        converter.String(e.Type),
		Url:         converter.String(e.URL),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Parameters: &params,
			Scheme:     converter.String(e.Scheme),
		},
		ServiceEndpointProjectReferences: &[]serviceendpoint.ServiceEndpointProjectReference{
			{
				ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
				Name:             converter.String(e.Name),
				Description:      converter.String(e.Description),
			},
		},
	}
	if len(e.Data) > 0 {
		data := make(map[string]string, len(e.Data))
		for k, v := range e.Data {
			data[k] = v
		}
		ep.Data = &data
	}
	return ep
}

// seFeedRepoParseIDs parses the project and endpoint IDs held in state or plan.
func seFeedRepoParseIDs(projectID, endpointID string) (uuid.UUID, uuid.UUID, error) {
	project, err := uuid.Parse(projectID)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("project_id %q is not a UUID: %w", projectID, err)
	}
	if endpointID == "" {
		return project, uuid.Nil, nil
	}
	endpoint, err := uuid.Parse(endpointID)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("service endpoint id %q is not a UUID: %w", endpointID, err)
	}
	return project, endpoint, nil
}

// seFeedRepoCreate creates the endpoint and returns its ID and the
// authorization scheme the service recorded (the requested one when the
// response omits it).
func seFeedRepoCreate(ctx context.Context, c *client.AggregatedClient, projectID string, e seFeedRepoEndpoint) (string, string, error) {
	project, _, err := seFeedRepoParseIDs(projectID, "")
	if err != nil {
		return "", "", err
	}
	created, err := c.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: seFeedRepoBuild(e, project),
	})
	if err != nil {
		return "", "", fmt.Errorf("creating service endpoint: %w", err)
	}
	if created == nil || created.Id == nil {
		return "", "", fmt.Errorf("creating service endpoint: the service returned no ID")
	}
	return created.Id.String(), seFeedRepoScheme(created, e.Scheme), nil
}

// seFeedRepoUpdate updates the endpoint and returns the authorization scheme
// the service recorded (the requested one when the response omits it).
func seFeedRepoUpdate(ctx context.Context, c *client.AggregatedClient, projectID, endpointID string, e seFeedRepoEndpoint) (string, error) {
	project, id, err := seFeedRepoParseIDs(projectID, endpointID)
	if err != nil {
		return "", err
	}
	ep := seFeedRepoBuild(e, project)
	ep.Id = &id
	updated, err := c.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   ep,
		EndpointId: &id,
	})
	if err != nil {
		return "", fmt.Errorf("updating service endpoint %s: %w", id, err)
	}
	return seFeedRepoScheme(updated, e.Scheme), nil
}

// seFeedRepoScheme returns the authorization scheme of a write response,
// falling back to the requested scheme.
func seFeedRepoScheme(written *serviceendpoint.ServiceEndpoint, requested string) string {
	if written != nil && written.Authorization != nil && written.Authorization.Scheme != nil && *written.Authorization.Scheme != "" {
		return *written.Authorization.Scheme
	}
	return requested
}

// seFeedRepoGet reads the endpoint. A nil endpoint with a nil error means it
// is gone: the service answers 404 or an empty body for a deleted endpoint.
func seFeedRepoGet(ctx context.Context, c *client.AggregatedClient, projectID, endpointID string) (*serviceendpoint.ServiceEndpoint, error) {
	project, id, err := seFeedRepoParseIDs(projectID, endpointID)
	if err != nil {
		return nil, err
	}
	projectRef := project.String()
	ep, err := c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &id,
		Project:    &projectRef,
	})
	if err != nil {
		if seFeedRepoNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading service endpoint %s: %w", id, err)
	}
	if ep == nil || ep.Id == nil {
		return nil, nil
	}
	return ep, nil
}

// seFeedRepoDelete removes the endpoint from its project. An endpoint that is
// already gone is not an error.
func seFeedRepoDelete(ctx context.Context, c *client.AggregatedClient, projectID, endpointID string) error {
	project, id, err := seFeedRepoParseIDs(projectID, endpointID)
	if err != nil {
		return err
	}
	projectIDs := []string{project.String()}
	if err := c.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &id,
		ProjectIds: &projectIDs,
	}); err != nil {
		if seFeedRepoNotFound(err) {
			return nil
		}
		return fmt.Errorf("deleting service endpoint %s: %w", id, err)
	}
	return nil
}

// seFeedRepoAuthMap builds the computed authorization map from a scheme name.
func seFeedRepoAuthMap(ctx context.Context, scheme string) types.Map {
	m, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"scheme": scheme})
	return m
}

// seFeedRepoReadScheme returns the scheme recorded on a read endpoint.
func seFeedRepoReadScheme(ep *serviceendpoint.ServiceEndpoint) string {
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		return *ep.Authorization.Scheme
	}
	return ""
}

// seFeedRepoReadParam returns an authorization parameter of a read endpoint
// as a string value, null when the API did not return it (secrets never are).
func seFeedRepoReadParam(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if ep.Authorization != nil && ep.Authorization.Parameters != nil {
		if v, ok := (*ep.Authorization.Parameters)[key]; ok {
			return types.StringValue(v)
		}
	}
	return types.StringNull()
}

// seFeedRepoReadData returns a data entry of a read endpoint, null when absent.
func seFeedRepoReadData(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if ep.Data != nil {
		if v, ok := (*ep.Data)[key]; ok {
			return types.StringValue(v)
		}
	}
	return types.StringNull()
}

// seFeedRepoSet reports whether an optional string attribute carries a value.
func seFeedRepoSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// seFeedRepoNotFound reports whether err is the service's answer for an object
// that does not exist. The SDK returns its wrapped error by value or by
// pointer depending on whether the response had a body.
func seFeedRepoNotFound(err error) bool {
	var wrapped *azuredevops.WrappedError
	if errors.As(err, &wrapped) {
		return wrapped != nil && wrapped.StatusCode != nil && *wrapped.StatusCode == http.StatusNotFound
	}
	return utils.ResponseWasNotFound(err)
}
