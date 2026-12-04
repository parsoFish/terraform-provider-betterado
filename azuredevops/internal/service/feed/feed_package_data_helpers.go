package feed

import "github.com/hashicorp/terraform-plugin-framework/types"

// feedPackageStringPtr returns nil for a null, unknown or empty string.
func feedPackageStringPtr(s types.String) *string {
	if s.IsNull() || s.IsUnknown() || s.ValueString() == "" {
		return nil
	}
	v := s.ValueString()
	return &v
}

// feedPackageBoolPtr returns nil for a null or unknown bool.
func feedPackageBoolPtr(b types.Bool) *bool {
	if b.IsNull() || b.IsUnknown() {
		return nil
	}
	v := b.ValueBool()
	return &v
}
