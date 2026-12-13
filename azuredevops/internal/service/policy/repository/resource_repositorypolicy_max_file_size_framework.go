package repository

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// maxFileSizeSpec describes betterado_repository_policy_max_file_size: the
// size is in MiB on the resource and in bytes at the service.
var maxFileSizeSpec = policybase.Spec{
	TypeSuffix:      "_repository_policy_max_file_size",
	TypeID:          FileSize,
	Subject:         "repository policy max file size",
	Layout:          repositoryLayout,
	Data:            repositoryDataText,
	DataDescription: "Reads one File size restriction repository policy configuration.",
	Noun:            "file size restriction",
	Fields: []policybase.Field{
		{
			Attr: "max_file_size", Key: "maximumGitBlobSizeInBytes",
			Schema: schema.Float64Attribute{
				Required:    true,
				Description: "The largest file size, in MiB (1 MiB = 1048576 bytes), a push may add. It may be fractional as long as it is a whole number of bytes.",
				Validators:  []validator.Float64{maxFileSizeMiBValidator{}},
			},
			DataDescription: "The largest file size, in MiB, a push may add.",
			Encode: func(_ context.Context, in policybase.Values, out map[string]any) diag.Diagnostics {
				var diags diag.Diagnostics
				mib, _ := in["max_file_size"].(types.Float64)
				sizeBytes, err := maxFileSizeMiBToBytes(mib.ValueFloat64())
				if err != nil {
					diags.AddAttributeError(path.Root("max_file_size"), "Invalid max_file_size", err.Error())
					return diags
				}
				out["maximumGitBlobSizeInBytes"] = sizeBytes
				return diags
			},
			Decode: func(_ context.Context, pc *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics) {
				var diags diag.Diagnostics
				sizeBytes, ok := raw["maximumGitBlobSizeInBytes"].(float64)
				if !ok {
					diags.AddError("Invalid policy settings",
						fmt.Sprintf("policy configuration %d has no numeric maximumGitBlobSizeInBytes setting", *pc.Id))
					return nil, diags
				}
				// Whole bytes divided by a power of two stay exact in a float64, so
				// no size the service holds is truncated or rounded here.
				return types.Float64Value(sizeBytes / maxFileSizeUnitBytes), diags
			},
		},
		{
			Attr: "use_uncompressed_size", Key: "useUncompressedSize",
			Schema: schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     policybase.StaticBool(false),
				Description: "Whether the size check uses the uncompressed size of a file. Defaults to false.",
			},
			DataDescription: "Whether the size check uses the uncompressed size of a file.",
		},
	},
}

// NewMaxFileSizeResource returns the betterado_repository_policy_max_file_size resource.
func NewMaxFileSizeResource() resource.Resource { return policybase.NewResource(maxFileSizeSpec) }

// NewMaxFileSizeDataSource returns the betterado_repository_policy_max_file_size data source.
func NewMaxFileSizeDataSource() datasource.DataSource {
	return policybase.NewDataSource(maxFileSizeSpec)
}
