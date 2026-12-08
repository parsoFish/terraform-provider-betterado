package serviceendpoint

import (
	"context"
	"errors"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// What the credentialed repository endpoints (betterado_serviceendpoint_python_download, _python_upload
// and _subversion) share beyond the typed base: how they report identifiers and API errors, the
// authorization scheme they record after a write, and the not-found test (the share resource uses it too).
//
// Create and Update never read the endpoint back after the write: the state is built from the plan and
// from the write's own response, so the service's eventual consistency cannot hand the provider a stale
// object.

const (
	// seFeedRepoDefaultDescription is the description these resources default to; the schema says so.
	seFeedRepoDescriptionText = "The Service Endpoint description. Defaults to `Managed by Terraform`."

	seFeedRepoSchemeUsernamePassword = "UsernamePassword"
	seFeedRepoSchemeToken            = "Token"
)

// feedRepoStyle is how these kinds behave: identifiers and API errors name the operation, project_id is
// sent in its canonical form, and only a 404 means an endpoint is gone.
func feedRepoStyle() endpointStyle {
	return endpointStyle{
		ParseProject:        parseFeedRepoProject,
		ParseID:             parseFeedRepoID,
		CanonicalProject:    true,
		IsGone:              seFeedRepoNotFound,
		WrapAPIErrors:       true,
		NoIDDetail:          "creating service endpoint: the service returned no ID",
		DeleteToleratesGone: true,
	}
}

// feedRepoWriteState keeps the plan and records the authorization scheme the service recorded (the
// requested one when the response omits it).
func feedRepoWriteState(ctx context.Context, plan, _ endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error) {
	return plan.with(attrEndpointAuth, authorizationMap(ctx, seFeedRepoScheme(written, wire.Scheme))), nil
}

// seFeedRepoScheme returns the authorization scheme of a write response,
// falling back to the requested scheme.
func seFeedRepoScheme(written *serviceendpoint.ServiceEndpoint, requested string) string {
	if written != nil && written.Authorization != nil && written.Authorization.Scheme != nil && *written.Authorization.Scheme != "" {
		return *written.Authorization.Scheme
	}
	return requested
}

// seFeedRepoReadParam returns an authorization parameter of a read endpoint
// as a string value, null when the API did not return it (secrets never are).
func seFeedRepoReadParam(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if v, ok := responseParam(ep, key); ok {
		return types.StringValue(v)
	}
	return types.StringNull()
}

// seFeedRepoReadData returns a data entry of a read endpoint, null when absent.
func seFeedRepoReadData(ep *serviceendpoint.ServiceEndpoint, key string) types.String {
	if v, ok := responseData(ep, key); ok {
		return types.StringValue(v)
	}
	return types.StringNull()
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

// seFeedRepoSet reports whether an optional string attribute carries a value.
func seFeedRepoSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}
