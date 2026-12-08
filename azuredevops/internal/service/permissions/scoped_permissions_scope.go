package permissions

// scoped_permissions_scope.go holds the scope-attribute helpers shared by the
// typed permission resources built on scopedPermissionsSpec.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	scopedPermissionsUUID    = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	scopedPermissionsNumeric = regexp.MustCompile(`^[0-9]+$`)
)

// scopedPermissionsUUIDAttribute is a ForceNew UUID scope attribute.
func scopedPermissionsUUIDAttribute(required bool, description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    required,
		Optional:    !required,
		Description: description,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.RequiresReplace(),
		},
		Validators: []validator.String{
			validate.UUIDStringCanonical(),
		},
	}
}

// scopedPermissionsNumericAttribute is a ForceNew numeric-id scope attribute.
func scopedPermissionsNumericAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: description,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.RequiresReplace(),
		},
		Validators: []validator.String{
			stringvalidator.RegexMatches(scopedPermissionsNumeric, "must be a numeric id"),
		},
	}
}

// scopedPermissionsTokenParts strips prefix (when not empty) from token and
// splits the rest on "/", requiring between min and max parts, each non-empty.
func scopedPermissionsTokenParts(token, prefix string, min, max int) ([]string, error) {
	rest := token
	if prefix != "" {
		if !strings.HasPrefix(token, prefix+"/") {
			return nil, fmt.Errorf("token %q does not start with %q", token, prefix+"/")
		}
		rest = strings.TrimPrefix(token, prefix+"/")
	}
	parts := strings.Split(rest, "/")
	if len(parts) < min || len(parts) > max {
		return nil, fmt.Errorf("token %q has %d segments after the prefix, expected %d to %d", token, len(parts), min, max)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("token %q has an empty segment", token)
		}
	}
	return parts, nil
}
