//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestServicePrincipalEntitlementSchema_Implementation(t *testing.T) {
	ctx := context.Background()
	s := speTestResourceSchema(t)
	require.False(t, s.ValidateImplementation(ctx).HasError())

	var dsResp datasource.SchemaResponse
	NewServicePrincipalEntitlementDataSource().Schema(ctx, datasource.SchemaRequest{}, &dsResp)
	require.False(t, dsResp.Schema.ValidateImplementation(ctx).HasError())
}

func TestServicePrincipalEntitlementSchema_NewAttributes(t *testing.T) {
	s := speTestResourceSchema(t)

	computedOnly := []string{
		"date_created", "last_accessed_date", "group_assignments", "assignment_source",
		"license_display_name", "license_status", "license_status_message", "github_license_type", "principal_name",
		"subject_kind", "domain", "mail_address", "directory_alias", "is_deleted_in_origin",
		"meta_type", "application_id",
	}
	for _, name := range computedOnly {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		require.True(t, a.IsComputed(), name)
		require.False(t, a.IsOptional(), name)
		require.False(t, a.IsRequired(), name)
	}

	for _, name := range []string{"msdn_license_type", "project_entitlements"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		require.True(t, a.IsOptional(), name)
		require.True(t, a.IsComputed(), name)
	}

	nested := s.Attributes["project_entitlements"].(schema.ListNestedAttribute).NestedObject.Attributes
	for _, name := range []string{"project_id", "group_type"} {
		require.True(t, nested[name].IsRequired(), name)
	}
	require.True(t, nested["team_ids"].IsOptional())
	require.True(t, nested["team_ids"].IsComputed())
	for _, name := range []string{"project_name", "group_display_name", "team_names", "assignment_source", "project_permission_inherited"} {
		require.True(t, nested[name].IsComputed(), name)
		require.False(t, nested[name].IsOptional(), name)
	}
}

// The attributes that existed before must keep their shape.
func TestServicePrincipalEntitlementSchema_ExistingAttributesUnchanged(t *testing.T) {
	s := speTestResourceSchema(t)
	require.True(t, s.Attributes["origin_id"].IsRequired())
	for _, name := range []string{"origin", "account_license_type", "licensing_source"} {
		require.True(t, s.Attributes[name].IsOptional(), name)
		require.True(t, s.Attributes[name].IsComputed(), name)
	}
	for _, name := range []string{"id", "display_name", "descriptor"} {
		require.True(t, s.Attributes[name].IsComputed(), name)
		require.False(t, s.Attributes[name].IsOptional(), name)
	}
}

func TestServicePrincipalEntitlementDataSourceSchema_AllComputedExceptID(t *testing.T) {
	var resp datasource.SchemaResponse
	NewServicePrincipalEntitlementDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.True(t, resp.Schema.Attributes["id"].IsRequired())
	for name, a := range resp.Schema.Attributes {
		if name == "id" {
			continue
		}
		require.True(t, a.IsComputed(), name)
		require.False(t, a.IsOptional(), name)
	}
	nested := resp.Schema.Attributes["project_entitlements"].(dsschema.ListNestedAttribute).NestedObject.Attributes
	require.Len(t, nested, len(servicePrincipalEntitlementProjectAttrTypes))
	// The data source and resource models share one struct: every attribute must exist in both schemas.
	for name := range speTestResourceSchema(t).Attributes {
		_, ok := resp.Schema.Attributes[name]
		require.True(t, ok, "data source lacks %s", name)
	}
}

func speTestRunStringValidators(t *testing.T, name string, value types.String) bool {
	t.Helper()
	a := speTestResourceSchema(t).Attributes[name].(schema.StringAttribute)
	failed := false
	for _, v := range a.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), ConfigValue: value, Config: speTestConfigWith(t, types.StringNull(), types.StringNull())}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestServicePrincipalEntitlementValidators_AccountLicenseType(t *testing.T) {
	for _, ok := range []string{"express", "Express", "BASIC", "professional", "advanced", "stakeholder", "none", "earlyAdopter", "EARLYADOPTER"} {
		require.False(t, speTestRunStringValidators(t, "account_license_type", types.StringValue(ok)), ok)
	}
	for _, bad := range []string{"", "premium", "expres", "msdn"} {
		require.True(t, speTestRunStringValidators(t, "account_license_type", types.StringValue(bad)), bad)
	}
	require.False(t, speTestRunStringValidators(t, "account_license_type", types.StringUnknown()))
}

func TestServicePrincipalEntitlementValidators_LicensingSource(t *testing.T) {
	for _, ok := range []string{"none", "account", "Account", "MSDN", "profile", "auto", "trial"} {
		require.False(t, speTestRunStringValidators(t, "licensing_source", types.StringValue(ok)), ok)
	}
	for _, bad := range []string{"", "github", "accounts"} {
		require.True(t, speTestRunStringValidators(t, "licensing_source", types.StringValue(bad)), bad)
	}
}

func TestServicePrincipalEntitlementValidators_MsdnLicenseTypeValues(t *testing.T) {
	for _, ok := range []string{"none"} {
		require.False(t, speTestRunStringValidators(t, "msdn_license_type", types.StringValue(ok)), ok)
	}
	for _, bad := range []string{"gold", ""} {
		require.True(t, speTestRunStringValidators(t, "msdn_license_type", types.StringValue(bad)), bad)
	}
}

func speTestConfigWith(t *testing.T, source, msdn types.String) tfsdk.Config {
	t.Helper()
	m := speTestNullModel()
	m.LicensingSource = source
	m.MsdnLicenseType = msdn
	st := speTestState(t, m)
	return tfsdk.Config{Schema: st.Schema, Raw: st.Raw}
}

func TestServicePrincipalEntitlementValidators_MsdnTypeNeedsMsdnSource(t *testing.T) {
	check := func(source, msdn types.String) bool {
		resp := &validator.StringResponse{}
		servicePrincipalEntitlementMsdnSourceValidator{}.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("msdn_license_type"),
			Config:      speTestConfigWith(t, source, msdn),
			ConfigValue: msdn,
		}, resp)
		return resp.Diagnostics.HasError()
	}

	require.False(t, check(types.StringValue("msdn"), types.StringValue("professional")))
	require.False(t, check(types.StringValue("MSDN"), types.StringValue("enterprise")))
	require.False(t, check(types.StringValue("account"), types.StringValue("none")))
	require.False(t, check(types.StringNull(), types.StringNull()))
	require.False(t, check(types.StringUnknown(), types.StringValue("professional")))

	require.True(t, check(types.StringValue("account"), types.StringValue("professional")))
	// An unset licensing_source defaults to account.
	require.True(t, check(types.StringNull(), types.StringValue("premium")))
}

func TestServicePrincipalEntitlementValidators_ProjectEntitlementFields(t *testing.T) {
	nested := speTestResourceSchema(t).Attributes["project_entitlements"].(schema.ListNestedAttribute).NestedObject.Attributes

	run := func(attrName, value string) bool {
		failed := false
		for _, v := range nested[attrName].(schema.StringAttribute).Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	for _, ok := range []string{"projectStakeholder", "projectReader", "projectContributor", "projectAdministrator", "custom"} {
		require.False(t, run("group_type", ok), ok)
	}
	for _, bad := range []string{"", "contributor", "ProjectReader"} {
		require.True(t, run("group_type", bad), bad)
	}
	require.False(t, run("project_id", speTestProjectID.String()))
	require.True(t, run("project_id", "not-a-uuid"))

	teamValidators := nested["team_ids"].(schema.SetAttribute).Validators
	check := func(values ...string) bool {
		elems := types.SetValueMust(types.StringType, nil)
		if len(values) > 0 {
			vals := make([]attr.Value, 0, len(values))
			for _, v := range values {
				vals = append(vals, types.StringValue(v))
			}
			elems = types.SetValueMust(types.StringType, vals)
		}
		failed := false
		for _, v := range teamValidators {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("team_ids"), ConfigValue: elems}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	require.False(t, check(speTestTeamID.String()))
	require.True(t, check("team-one"))
}

func TestServicePrincipalEntitlementPlanModifier_RemovedProjectReplaces(t *testing.T) {
	run := func(state, plan types.List) bool {
		resp := &planmodifier.ListResponse{}
		servicePrincipalEntitlementProjectsReplace{}.PlanModifyList(context.Background(),
			planmodifier.ListRequest{StateValue: state, PlanValue: plan}, resp)
		require.False(t, resp.Diagnostics.HasError())
		return resp.RequiresReplace
	}
	a := speTestPlannedProject(speTestProjectID, "projectReader", types.SetUnknown(types.StringType))
	b := speTestPlannedProject(speTestSecondProject, "projectReader", types.SetUnknown(types.StringType))
	null := speTestNullModel().ProjectEntitlements
	unknown := types.ListUnknown(types.ObjectType{AttrTypes: servicePrincipalEntitlementProjectAttrTypes})

	require.True(t, run(speTestProjectList(t, a, b), speTestProjectList(t, a)), "dropping a project replaces")
	require.True(t, run(speTestProjectList(t, a), speTestProjectList(t)), "dropping the last project replaces")
	require.False(t, run(speTestProjectList(t, a), speTestProjectList(t, a, b)), "adding a project updates in place")
	require.False(t, run(speTestProjectList(t, a), speTestProjectList(t, a)), "no change")
	require.False(t, run(null, speTestProjectList(t, a)), "create")
	require.False(t, run(speTestProjectList(t, a), unknown), "unconfigured keeps the state")
}
