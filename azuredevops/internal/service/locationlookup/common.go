package locationlookup

// common.go — helpers shared by the betterado_resource_area and
// betterado_service_definitions data sources, which read the organisation's
// location service (resource areas and the service definition registry).

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// locationLookupConfigureClient extracts the aggregated client from the
// provider data handed to a data source.
func locationLookupConfigureClient(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	agg, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", providerData))
		return nil, diags
	}
	return agg, diags
}

// locationLookupString converts an optional API string to a framework value,
// null when the service omitted it.
func locationLookupString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// locationLookupUUID converts an optional API UUID to a framework value, null
// when the service omitted it.
func locationLookupUUID(u *uuid.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}

// locationLookupUUIDValidator rejects a string that is not a UUID, and the
// empty UUID (the service refuses it as an area or host id).
type locationLookupUUIDValidator struct{}

func (locationLookupUUIDValidator) Description(context.Context) string {
	return "value must be a UUID other than the empty UUID"
}

func (v locationLookupUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (locationLookupUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	parsed, err := uuid.Parse(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err))
		return
	}
	if parsed == uuid.Nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", "the empty UUID is not accepted")
	}
}
