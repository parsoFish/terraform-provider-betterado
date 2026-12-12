package repository

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// maxPathLengthSpec describes betterado_repository_policy_max_path_length.
var maxPathLengthSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_max_path_length",
	TypeID:          PathLength,
	Subject:         "repository policy max path length",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one Path Length restriction repository policy configuration.",
	Noun:            "path length restriction",
	Fields: []policybase.Field{{
		Attr: "max_path_length", Key: "maxPathLength",
		Schema:          schema.Int64Attribute{Required: true},
		DataDescription: "The longest file path, in characters, a push may add.",
		Decode: func(_ context.Context, pc *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
			var diags diag.Diagnostics
			length, ok := raw["maxPathLength"].(float64)
			if !ok {
				diags.AddError("Invalid policy settings",
					fmt.Sprintf("policy configuration %d has no numeric maxPathLength setting", *pc.Id))
				return nil, diags
			}
			return types.Int64Value(int64(length)), diags
		},
	}},
}

// NewMaxPathLengthResource returns the betterado_repository_policy_max_path_length resource.
func NewMaxPathLengthResource() resource.Resource { return policybase.NewResource(maxPathLengthSpec) }

// NewMaxPathLengthDataSource returns the betterado_repository_policy_max_path_length data source.
func NewMaxPathLengthDataSource() datasource.DataSource {
	return policybase.NewDataSource(maxPathLengthSpec)
}
