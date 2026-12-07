package identity

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

const (
	identityClaimsPropertyAccount = "Account"
	identityClaimsPropertyMail    = "Mail"
	identityClaimsStringType      = "System.String"
)

// identityClaimsExpand builds the source identity sent to the claims route
// from the plan.
func identityClaimsExpand(plan identityClaimsModel) *identity.Identity {
	source := &identity.Identity{}
	descriptor := plan.SourceDescriptor.ValueString()
	source.Descriptor = &descriptor
	if !plan.ProviderName.IsNull() && !plan.ProviderName.IsUnknown() {
		name := plan.ProviderName.ValueString()
		source.ProviderDisplayName = &name
	}

	properties := map[string]interface{}{}
	if !plan.Account.IsNull() && !plan.Account.IsUnknown() {
		properties[identityClaimsPropertyAccount] = identityClaimsProperty(plan.Account.ValueString())
	}
	if !plan.Mail.IsNull() && !plan.Mail.IsUnknown() {
		properties[identityClaimsPropertyMail] = identityClaimsProperty(plan.Mail.ValueString())
	}
	if len(properties) > 0 {
		source.Properties = properties
	}
	return source
}

// identityClaimsProperty wraps a string in the {"$type","$value"} envelope the
// Identity API uses for property values.
func identityClaimsProperty(value string) map[string]interface{} {
	return map[string]interface{}{"$type": identityClaimsStringType, "$value": value}
}

// identityClaimsFlatten copies the computed attributes of an identity into
// the model. The configurable inputs are never overwritten, except that an
// imported resource, which has no source descriptor yet, takes the identity's
// current descriptor.
func identityClaimsFlatten(model *identityClaimsModel, found *identity.Identity) {
	if found.Id != nil {
		model.ID = types.StringValue(found.Id.String())
	}
	model.Descriptor = identityPtrStringValue(found.Descriptor)
	model.SubjectDescriptor = identityPtrStringValue(found.SubjectDescriptor)
	model.DisplayName = identityClaimsDisplayName(found)
	model.IsActive = identityPtrBoolValue(found.IsActive)
	if model.SourceDescriptor.IsNull() || model.SourceDescriptor.IsUnknown() {
		model.SourceDescriptor = model.Descriptor
	}
}

// identityClaimsDisplayName prefers the custom display name over the one the
// identity provider gave.
func identityClaimsDisplayName(found *identity.Identity) types.String {
	if found.CustomDisplayName != nil && *found.CustomDisplayName != "" {
		return types.StringValue(*found.CustomDisplayName)
	}
	return identityPtrStringValue(found.ProviderDisplayName)
}
