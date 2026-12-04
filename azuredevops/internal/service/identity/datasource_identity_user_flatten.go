package identity

import (
	"context"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

// identityUserNonBlank matches a string with at least one non-space character.
var identityUserNonBlank = regexp.MustCompile(`\S`)

func identityUserString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// identityUserFlag reads a flag the service omits when it is false.
func identityUserFlag(v *bool) types.Bool {
	return types.BoolValue(v != nil && *v)
}

func identityUserInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func identityUserUUID(v *uuid.UUID) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.String())
}

func identityUserStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, *values)
}

func identityUserUUIDList(ctx context.Context, values *[]uuid.UUID) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	ids := make([]string, 0, len(*values))
	for _, id := range *values {
		ids = append(ids, id.String())
	}
	return types.ListValueFrom(ctx, types.StringType, ids)
}

// flattenIdentityUser copies the identity into the model's computed attributes.
// The caller has checked that user.Id is set.
func flattenIdentityUser(ctx context.Context, model *identityUserDataSourceModel, user *identity.Identity) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	model.ID = identityUserUUID(user.Id)
	// descriptor and subject_descriptor have always been "" rather than null when absent.
	model.Descriptor = types.StringValue("")
	if user.Descriptor != nil {
		model.Descriptor = types.StringValue(*user.Descriptor)
	}
	model.SubjectDescriptor = types.StringValue("")
	if user.SubjectDescriptor != nil {
		model.SubjectDescriptor = types.StringValue(*user.SubjectDescriptor)
	}
	model.ProviderDisplayName = identityUserString(user.ProviderDisplayName)
	model.CustomDisplayName = identityUserString(user.CustomDisplayName)
	model.IsActive = identityUserFlag(user.IsActive)
	model.IsContainer = identityUserFlag(user.IsContainer)
	model.MasterID = identityUserUUID(user.MasterId)
	model.MetaTypeID = identityUserInt64(user.MetaTypeId)
	model.ResourceVersion = identityUserInt64(user.ResourceVersion)
	model.SocialDescriptor = identityUserString(user.SocialDescriptor)
	model.UniqueUserID = identityUserInt64(user.UniqueUserId)

	model.MemberIDs, d = identityUserUUIDList(ctx, user.MemberIds)
	diags.Append(d...)
	model.MemberOf, d = identityUserStringList(ctx, user.MemberOf)
	diags.Append(d...)
	model.Members, d = identityUserStringList(ctx, user.Members)
	diags.Append(d...)

	model.Properties, d = types.MapValueFrom(ctx, types.StringType, identityUserPropertyStrings(user.Properties))
	diags.Append(d...)
	return diags
}
