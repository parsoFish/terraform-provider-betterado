package taskagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
)

// elasticPoolOSTypes and elasticPoolOrchestrationTypes list the values the API
// accepts, in the case it returns them.
var (
	elasticPoolOSTypes = []string{
		string(elastic.OperatingSystemTypeValues.Windows),
		string(elastic.OperatingSystemTypeValues.Linux),
	}
	elasticPoolOrchestrationTypes = []string{
		string(elastic.OrchestrationTypeValues.Uniform),
		string(elastic.OrchestrationTypeValues.Flexible),
	}
)

// elasticPoolUUIDValidator rejects a string that is not a UUID, so a malformed
// service endpoint id or scope fails at plan instead of at apply (the SDKv2
// IsUUID behaviour).
type elasticPoolUUIDValidator struct{}

func elasticPoolUUID() validator.String { return elasticPoolUUIDValidator{} }

func (elasticPoolUUIDValidator) Description(_ context.Context) string {
	return "value must be a UUID"
}

func (v elasticPoolUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (elasticPoolUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID",
			fmt.Sprintf("Attribute %s must be a UUID, got %q: %s", req.Path, req.ConfigValue.ValueString(), err))
	}
}
