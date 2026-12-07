package build

// build06_common.go — helpers shared by the data sources of the build06 package: the run tags and
// run properties of one build, and the source provider catalogue, repositories, branches and pull
// requests that the build area serves through a source provider.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// build06UUIDPattern matches the canonical text form of a UUID.
const build06UUIDPattern = `^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`

// build06UUIDRegexp is build06UUIDPattern compiled once.
var build06UUIDRegexp = regexp.MustCompile(build06UUIDPattern)

// build06ConfigureClient returns the aggregated client a data source was configured with, or nil
// when the provider has not been configured yet. A wrong type is reported on diags' owner.
func build06ConfigureClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse, typeName string) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("%s: expected *client.AggregatedClient, got %T", typeName, req.ProviderData))
		return nil
	}
	return c
}

// build06NonEmptyValidators is the validator list of a required string that must not be blank.
func build06NonEmptyValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// build06UUIDValidators is the validator list of an optional string that must be a UUID.
func build06UUIDValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(build06UUIDRegexp, "must be a UUID"),
	}
}

// build06ServiceEndpointID parses the optional service_endpoint_id of a source provider lookup.
// An unset value gives a nil pointer, which the SDK leaves out of the query.
func build06ServiceEndpointID(v types.String) (*uuid.UUID, error) {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		return nil, fmt.Errorf("service_endpoint_id %q is not a UUID: %w", v.ValueString(), err)
	}
	return &id, nil
}

// build06OptionalString returns a pointer to the value of an optional string, nil when it is unset.
func build06OptionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}

// build06JoinID builds a data source ID from the parts that are set.
func build06JoinID(parts ...string) string {
	set := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			set = append(set, p)
		}
	}
	return strings.Join(set, "/")
}
