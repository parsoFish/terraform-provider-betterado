package policytype

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var pathID = path.Root("id")

// policyTypeObject is the shape of one policy type in a list attribute.
type policyTypeObject struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	Description types.String `tfsdk:"description"`
}

// policyTypeClientFromProviderData extracts the aggregated client, or records a
// diagnostic when the provider data has an unexpected type.
func policyTypeClientFromProviderData(data any, diags *diag.Diagnostics) *client.AggregatedClient {
	if data == nil {
		return nil
	}
	agg, ok := data.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", data))
		return nil
	}
	return agg
}

// flattenPolicyType maps an SDK policy type to its Terraform object. An absent
// field becomes null, never an empty string.
func flattenPolicyType(pt *policy.PolicyType) policyTypeObject {
	out := policyTypeObject{
		ID:          types.StringNull(),
		DisplayName: types.StringNull(),
		Description: types.StringNull(),
	}
	if pt == nil {
		return out
	}
	if pt.Id != nil {
		out.ID = types.StringValue(pt.Id.String())
	}
	if pt.DisplayName != nil {
		out.DisplayName = types.StringValue(*pt.DisplayName)
	}
	if pt.Description != nil {
		out.Description = types.StringValue(*pt.Description)
	}
	return out
}
