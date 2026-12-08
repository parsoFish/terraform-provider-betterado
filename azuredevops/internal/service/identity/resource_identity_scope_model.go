package identity

import (
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// identityScopeModel is the tfsdk model of betterado_identity_scope.
type identityScopeModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	ScopeType             types.String `tfsdk:"scope_type"`
	ParentID              types.String `tfsdk:"parent_id"`
	AdminGroupName        types.String `tfsdk:"admin_group_name"`
	AdminGroupDescription types.String `tfsdk:"admin_group_description"`
	CreatorID             types.String `tfsdk:"creator_id"`
	Administrators        types.String `tfsdk:"administrators"`
	LocalScopeID          types.String `tfsdk:"local_scope_id"`
	SecuringHostID        types.String `tfsdk:"securing_host_id"`
	SubjectDescriptor     types.String `tfsdk:"subject_descriptor"`
	IsActive              types.Bool   `tfsdk:"is_active"`
	IsGlobal              types.Bool   `tfsdk:"is_global"`
}

// identityScopeUUIDPattern is the canonical 8-4-4-4-12 hexadecimal UUID form.
var identityScopeUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identityScopeUUIDValidator rejects a value that is not a canonical UUID at plan time.
func identityScopeUUIDValidator() validator.String {
	return validate.UUIDStringCanonical()
}

// identityScopeNonBlankValidator rejects an empty or whitespace-only value.
func identityScopeNonBlankValidator() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be empty or blank")
}

// identityScopeTypeValidator accepts the scope types the identity service defines.
func identityScopeTypeValidator() validator.String {
	return stringvalidator.OneOf(
		string(identity.GroupScopeTypeValues.Generic),
		string(identity.GroupScopeTypeValues.ServiceHost),
		string(identity.GroupScopeTypeValues.TeamProject),
	)
}

func identityScopeUUIDString(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}

func identityScopeOptString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// identityScopeNullModel is a model with every attribute null.
func identityScopeNullModel() identityScopeModel {
	return identityScopeModel{
		ID: types.StringNull(), Name: types.StringNull(), ScopeType: types.StringNull(),
		ParentID: types.StringNull(), AdminGroupName: types.StringNull(),
		AdminGroupDescription: types.StringNull(), CreatorID: types.StringNull(),
		Administrators: types.StringNull(), LocalScopeID: types.StringNull(),
		SecuringHostID: types.StringNull(), SubjectDescriptor: types.StringNull(),
		IsActive: types.BoolNull(), IsGlobal: types.BoolNull(),
	}
}

// identityScopeFromAPI returns prev with every attribute the service serves
// replaced by the scope the API returned. The create-only inputs
// (admin_group_name, admin_group_description, creator_id) are not part of a
// scope read and are carried over from prev. An attribute the response omits
// keeps its prior known value, so a sparse response never blanks a configured
// field; the booleans the service omits when false read as false.
func identityScopeFromAPI(prev identityScopeModel, scope *identity.IdentityScope, fallbackID string) identityScopeModel {
	next := prev
	switch {
	case scope != nil && scope.Id != nil:
		next.ID = types.StringValue(scope.Id.String())
	case fallbackID != "":
		next.ID = types.StringValue(fallbackID)
	}
	if scope == nil {
		next.IsActive = identityScopeKnownBool(prev.IsActive)
		next.IsGlobal = identityScopeKnownBool(prev.IsGlobal)
		return identityScopeKnownStrings(next)
	}
	if scope.Name != nil {
		next.Name = types.StringValue(*scope.Name)
	}
	// The service omits the default scope type from a response (a generic
	// scope reads back without one), so an absent value is generic.
	next.ScopeType = types.StringValue(string(identity.GroupScopeTypeValues.Generic))
	if scope.ScopeType != nil {
		next.ScopeType = types.StringValue(string(*scope.ScopeType))
	}
	if scope.ParentId != nil {
		next.ParentID = types.StringValue(scope.ParentId.String())
	}
	next.Administrators = identityScopeOptString(scope.Administrators)
	next.LocalScopeID = identityScopeUUIDString(scope.LocalScopeId)
	next.SecuringHostID = identityScopeUUIDString(scope.SecuringHostId)
	next.SubjectDescriptor = identityScopeOptString(scope.SubjectDescriptor)
	next.IsActive = types.BoolValue(scope.IsActive != nil && *scope.IsActive)
	next.IsGlobal = types.BoolValue(scope.IsGlobal != nil && *scope.IsGlobal)
	return identityScopeKnownStrings(next)
}

func identityScopeKnownBool(b types.Bool) types.Bool {
	if b.IsUnknown() {
		return types.BoolNull()
	}
	return b
}

// identityScopeKnownStrings turns any still-unknown computed string into null,
// so state never holds an unknown value after apply.
func identityScopeKnownStrings(m identityScopeModel) identityScopeModel {
	for _, s := range []*types.String{&m.Name, &m.ScopeType, &m.ParentID, &m.Administrators, &m.LocalScopeID, &m.SecuringHostID, &m.SubjectDescriptor} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	return m
}

// identityScopeKnownValue returns the string of a known, non-null value, else "".
func identityScopeKnownValue(s types.String) string {
	if s.IsNull() || s.IsUnknown() {
		return ""
	}
	return s.ValueString()
}
