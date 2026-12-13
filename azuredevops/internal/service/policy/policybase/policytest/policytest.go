// Package policytest holds what the tests of a policy type share: building the
// resource or data source of a Spec around a client, and moving between the
// typed model structs the tests write fixtures with and the Values the base
// works on.
package policytest

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// NewResource returns the resource of spec configured with c. Configure here is
// a unit-test setup call: there is no request, so it takes context.Background().
func NewResource(spec policybase.Spec, c *client.AggregatedClient) resource.Resource {
	r := policybase.NewResource(spec)
	if rc, ok := r.(resource.ResourceWithConfigure); ok {
		rc.Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resource.ConfigureResponse{})
	}
	return r
}

// NewDataSource returns the data source of spec configured with c, with
// context.Background() for the same reason as NewResource.
func NewDataSource(spec policybase.Spec, c *client.AggregatedClient) datasource.DataSource {
	d := policybase.NewDataSource(spec)
	if dc, ok := d.(datasource.DataSourceWithConfigure); ok {
		dc.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: c}, &datasource.ConfigureResponse{})
	}
	return d
}

// Values reads a typed model (a struct with tfsdk tags) as the attribute
// values of spec's resource.
func Values(ctx context.Context, spec policybase.Spec, model any) (policybase.Values, diag.Diagnostics) {
	state := tfsdk.State{Schema: spec.ResourceSchema()}
	diags := state.Set(ctx, model)
	if diags.HasError() {
		return nil, diags
	}
	var obj types.Object
	diags.Append(state.Get(ctx, &obj)...)
	return policybase.Values(obj.Attributes()), diags
}

// Expand expands a typed model the way a Create or Update does.
func Expand(ctx context.Context, spec policybase.Spec, model any) (*policy.PolicyConfiguration, string, diag.Diagnostics) {
	values, diags := Values(ctx, spec, model)
	if diags.HasError() {
		return nil, "", diags
	}
	return spec.Expand(ctx, values)
}

// Flatten flattens a configuration the service returned into model, a pointer
// to a typed model.
func Flatten(ctx context.Context, spec policybase.Spec, model any, pc *policy.PolicyConfiguration, projectID string) diag.Diagnostics {
	values, diags := spec.Flatten(ctx, policybase.Values{}, pc, projectID)
	if diags.HasError() {
		return diags
	}
	attrTypes := spec.ResourceSchema().Type().(basetypes.ObjectType).AttrTypes
	obj, d := types.ObjectValue(attrTypes, map[string]attr.Value(values))
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	diags.Append(obj.As(ctx, model, basetypes.ObjectAsOptions{})...)
	return diags
}

// MatchTypeAttribute is the match_type attribute of the scope block of a
// branch policy's resource schema.
func MatchTypeAttribute(spec policybase.Spec) rschema.StringAttribute {
	settings := spec.ResourceSchema().Blocks["settings"].(rschema.ListNestedBlock)
	scope := settings.NestedObject.Blocks["scope"].(rschema.ListNestedBlock)
	return scope.NestedObject.Attributes["match_type"].(rschema.StringAttribute)
}
