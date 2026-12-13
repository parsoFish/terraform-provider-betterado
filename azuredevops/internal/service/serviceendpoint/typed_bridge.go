package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// A kind with nested blocks, secrets that must not be sent again when unchanged, and a long mapping to the
// service keeps its typed model for that mapping: the specification converts the base's values to the
// model and back, and the base still owns everything else.

// modelOf decodes the values of an object into the typed model M of the kind.
func modelOf[M any](ctx context.Context, attrTypes map[string]attr.Type, v endpointValues) (M, diag.Diagnostics) {
	var model M
	obj, diags := types.ObjectValue(attrTypes, v)
	if diags.HasError() {
		return model, diags
	}
	diags.Append(obj.As(ctx, &model, basetypes.ObjectAsOptions{})...)
	return model, diags
}

// valuesOfModel is the inverse of modelOf.
func valuesOf[M any](ctx context.Context, attrTypes map[string]attr.Type, model M) (endpointValues, diag.Diagnostics) {
	obj, diags := types.ObjectValueFrom(ctx, attrTypes, model)
	if diags.HasError() {
		return nil, diags
	}
	return endpointValues(obj.Attributes()), diags
}

// wireOfEndpoint is what a kind that builds the request object itself sends: its url, scheme, parameters and data.
func wireOfEndpoint(ep *serviceendpoint.ServiceEndpoint) endpointWire {
	wire := endpointWire{URL: ep.Url, NoAuthorization: ep.Authorization == nil}
	if ep.Type != nil {
		wire.Type = *ep.Type
	}
	if ep.Authorization != nil {
		if ep.Authorization.Scheme != nil {
			wire.Scheme = *ep.Authorization.Scheme
		}
		if ep.Authorization.Parameters != nil {
			wire.Params = *ep.Authorization.Parameters
		}
	}
	if ep.Data != nil {
		wire.Data = *ep.Data
	}
	return wire
}
