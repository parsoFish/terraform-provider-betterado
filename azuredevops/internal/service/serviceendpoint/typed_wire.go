package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// What a response carries, read the way the typed endpoints read it.

// responseParam returns the named authorization parameter of a response and
// whether the service returned it.
func responseParam(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep == nil || ep.Authorization == nil || ep.Authorization.Parameters == nil {
		return "", false
	}
	v, ok := (*ep.Authorization.Parameters)[key]
	return v, ok
}

// responseData returns the named entry of a response's data map and whether
// the service returned it.
func responseData(ep *serviceendpoint.ServiceEndpoint, key string) (string, bool) {
	if ep == nil || ep.Data == nil {
		return "", false
	}
	v, ok := (*ep.Data)[key]
	return v, ok
}

// responseScheme returns the response's authorization scheme, empty when absent.
func responseScheme(ep *serviceendpoint.ServiceEndpoint) string {
	if ep != nil && ep.Authorization != nil && ep.Authorization.Scheme != nil {
		return *ep.Authorization.Scheme
	}
	return ""
}

// refreshedParam sets the string attribute name from an authorization
// parameter when the response carries it, and keeps the current value
// otherwise (the service never returns a secret).
func (v endpointValues) refreshedParam(ep *serviceendpoint.ServiceEndpoint, name, key string) endpointValues {
	if got, ok := responseParam(ep, key); ok {
		return v.with(name, types.StringValue(got))
	}
	return v
}

// refreshedParamNonEmpty is refreshedParam for a value that counts as returned only when not empty.
func (v endpointValues) refreshedParamNonEmpty(ep *serviceendpoint.ServiceEndpoint, name, key string) endpointValues {
	if got, ok := responseParam(ep, key); ok && got != "" {
		return v.with(name, types.StringValue(got))
	}
	return v
}

// refreshedData sets the string attribute name from an entry of the data map
// when the response carries it.
func (v endpointValues) refreshedData(ep *serviceendpoint.ServiceEndpoint, name, key string) endpointValues {
	if got, ok := responseData(ep, key); ok {
		return v.with(name, types.StringValue(got))
	}
	return v
}

// refreshedDataNonEmpty is refreshedData for a value that counts as returned only when not empty.
func (v endpointValues) refreshedDataNonEmpty(ep *serviceendpoint.ServiceEndpoint, name, key string) endpointValues {
	if got, ok := responseData(ep, key); ok && got != "" {
		return v.with(name, types.StringValue(got))
	}
	return v
}

// expandTokenOrBasic is Expand for a kind configured with an
// authentication_token or an authentication_basic block (one of them is
// required) and a url.
func expandTokenOrBasic(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
	wire := endpointWire{URL: converter.String(plan.str(attrEndpointURL).ValueString())}
	if token, ok := plan.first("authentication_token"); ok {
		wire.Scheme = "Token"
		wire.Params = map[string]string{"apitoken": token.str("token").ValueString()}
		return wire, nil
	}
	if basic, ok := plan.first("authentication_basic"); ok {
		wire.Scheme = "UsernamePassword"
		wire.Params = map[string]string{
			"username": basic.str("username").ValueString(),
			"password": basic.str("password").ValueString(),
		}
		return wire, nil
	}
	return endpointWire{}, expandError(fmt.Errorf("one of authentication_token or authentication_basic must be specified"))
}

// stringSet reports whether an optional string attribute holds a value.
func stringSet(v types.String) bool {
	return !v.IsNull() && v.ValueString() != ""
}

// withWrittenCommon takes the name, description and url from a write's own response where it carries them.
func (v endpointValues) withWrittenCommon(written *serviceendpoint.ServiceEndpoint, urlAttr string) endpointValues {
	out := v.
		withEndpointString(attrEndpointName, written.Name).
		withEndpointString(attrEndpointDesc, written.Description)
	return out.withEndpointString(urlAttr, written.Url)
}
