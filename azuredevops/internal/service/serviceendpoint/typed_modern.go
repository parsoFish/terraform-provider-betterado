package serviceendpoint

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// The conventions of the kinds that were written last: identifiers are parsed
// with the parser's own message, state after a write is built from the
// response, and deleting an endpoint that is gone is not an error.

const modernMaxDescriptionLength = 4096

var (
	nonBlankRegexp = regexp.MustCompile(`\S`)
	httpURLRegexp  = regexp.MustCompile(`^https?://\S+$`)
)

// nonBlankValidators validates a string that must hold something.
func nonBlankValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(nonBlankRegexp, "must not be blank")}
}

// modernCommon is how these kinds vary the shared attributes.
func modernCommon() endpointCommon {
	return endpointCommon{
		ProjectIDCanonical:       true,
		NameValidators:           nonBlankValidators(),
		DescriptionValidators:    []validator.String{stringvalidator.LengthAtMost(modernMaxDescriptionLength)},
		AuthorizationDescription: "Specifies the authorization scheme.",
	}
}

// modernStyle is how these kinds behave.
func modernStyle() endpointStyle {
	return endpointStyle{
		ParseProject:        projectForEveryOp(parseProjectInBuild("Error building service endpoint")),
		ParseID:             sameForEveryOp(parseWithError("Invalid service endpoint ID")),
		DeleteToleratesGone: true,
	}
}

// keptUnlessReturned keeps the prior value unless the response carries a
// non-empty one. Use it for an attribute the service may leave out of a
// response.
func keptUnlessReturned(prior types.String, got string, present bool) types.String {
	if present && got != "" {
		return types.StringValue(got)
	}
	return prior
}

// filledWhenUnknown resolves an Optional+Computed attribute after a write: a
// value the plan already holds stands, an unknown takes the response's value
// (empty when the response has none), so state never holds an unknown.
func filledWhenUnknown(plan types.String, got string, present bool) types.String {
	if !plan.IsUnknown() {
		return plan
	}
	if present {
		return types.StringValue(got)
	}
	return types.StringValue("")
}

// computedFromResponse resolves a Computed attribute after a write or a read:
// the response's value wins, then the plan's known value, then the empty string.
func computedFromResponse(plan types.String, got string, present bool) types.String {
	if present {
		return types.StringValue(got)
	}
	if plan.IsUnknown() || plan.IsNull() {
		return types.StringValue("")
	}
	return plan
}

// computedBoolFromResponse resolves a Computed boolean the service returns as a
// string. An absent value keeps the prior known one, else false; a value that
// is not a boolean is an error.
func computedBoolFromResponse(prior types.Bool, got string, present bool, name string) (types.Bool, error) {
	if !present || got == "" {
		if prior.IsUnknown() || prior.IsNull() {
			return types.BoolValue(false), nil
		}
		return prior, nil
	}
	b, err := strconv.ParseBool(got)
	if err != nil {
		return prior, fmt.Errorf("the service returned %q for %s, which is not a boolean", got, name)
	}
	return types.BoolValue(b), nil
}

// modernWire is what a modern kind sends: empty parameters and data values are
// left out, the url only when there is one, and parameters and data are always
// present.
func modernWire(url, scheme string, params, data map[string]string) endpointWire {
	wire := endpointWire{Scheme: scheme, Params: withoutEmpty(params), Data: withoutEmpty(data)}
	if url != "" {
		wire.URL = converter.String(url)
	}
	return wire
}

// withoutEmpty returns a copy of m without its empty values.
func withoutEmpty(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if v != "" {
			out[k] = v
		}
	}
	return out
}
