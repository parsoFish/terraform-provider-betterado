package identity

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// identityMembershipQueryValues are the QueryMembership values the Identity
// Members and MembersOf routes accept.
var identityMembershipQueryValues = []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"}

// identityMembershipUUIDPattern matches an identity id (storage key), a GUID.
var identityMembershipUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identityMembershipIDValidators validate an identity id given by the user.
func identityMembershipIDValidators() []validator.String {
	return []validator.String{
		validate.UUIDStringCanonical(),
	}
}

// identityMembershipQueryValidators validate the query_membership attribute.
func identityMembershipQueryValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(identityMembershipQueryValues...)}
}

// identityMembershipQuery converts the optional query_membership attribute to
// the SDK argument; a null or unknown value yields nil so the service default
// (Direct) applies.
func identityMembershipQuery(v types.String) *identity.QueryMembership {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	values := identity.QueryMembershipValues
	var q identity.QueryMembership
	switch v.ValueString() {
	case "None":
		q = values.None
	case "Direct":
		q = values.Direct
	case "Expanded":
		q = values.Expanded
	case "ExpandedUp":
		q = values.ExpandedUp
	case "ExpandedDown":
		q = values.ExpandedDown
	default:
		// The validator keeps other values out; pass an unexpected one through
		// so the service rejects it rather than the provider guessing.
		q = identity.QueryMembership(v.ValueString())
	}
	return &q
}

// identityMembershipDescriptorSet builds the set of descriptors a membership
// route returned. A nil slice yields an empty set, never null.
func identityMembershipDescriptorSet(descriptors *[]string) (types.Set, diag.Diagnostics) {
	values := []string{}
	if descriptors != nil {
		values = append(values, *descriptors...)
	}
	sort.Strings(values)
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValue(types.StringType, elems)
}

// identityMembershipSingle reads the answer of a single membership check. The
// service answers the descriptor of the member (or container) when the
// relationship exists and JSON null otherwise, which decodes to "".
func identityMembershipSingle(descriptor *string) (string, bool) {
	if descriptor == nil || *descriptor == "" {
		return "", false
	}
	return *descriptor, true
}

// identityMembershipError wraps a read failure with the route that failed.
func identityMembershipError(route string, err error) string {
	return fmt.Sprintf("%s: %v", route, err)
}
