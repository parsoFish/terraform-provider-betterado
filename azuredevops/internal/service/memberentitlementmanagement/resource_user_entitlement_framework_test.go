//go:build all || memberentitlementmanagement

package memberentitlementmanagement

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewUserEntitlementResource_Metadata(t *testing.T) {
	r := NewUserEntitlementResource()
	require.NotNil(t, r, "NewUserEntitlementResource() should return a non-nil resource")

	var metaResp resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &metaResp)

	require.Equal(t, "betterado_user_entitlement", metaResp.TypeName,
		"resource TypeName must be betterado_user_entitlement")
}

// buildUEConfig creates a tfsdk.Config for the UserEntitlement schema with the given attribute values.
func buildUEConfig(t *testing.T, attrOverrides map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	r := NewUserEntitlementResource()
	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	tfType := schemaResp.Schema.Type().TerraformType(context.Background())
	// Every attribute of the schema is null unless the test overrides it.
	base := map[string]tftypes.Value{}
	for name, attrType := range tfType.(tftypes.Object).AttributeTypes {
		base[name] = tftypes.NewValue(attrType, nil)
	}
	for k, v := range attrOverrides {
		base[k] = v
	}
	cfgVal := tftypes.NewValue(tfType, base)
	return tfsdk.Config{
		Raw:    cfgVal,
		Schema: schemaResp.Schema,
	}
}

// TestUserEntitlementResource_ConfigValidators_PrincipalNameExclusive verifies that
// setting both principal_name and origin_id produces a diagnostic error.
func TestUserEntitlementResource_ConfigValidators_PrincipalNameExclusive(t *testing.T) {
	r := NewUserEntitlementResource()
	rv, ok := r.(resource.ResourceWithConfigValidators)
	require.True(t, ok, "UserEntitlementResource must implement ResourceWithConfigValidators")

	validators := rv.ConfigValidators(context.Background())
	require.Len(t, validators, 1)

	cfg := buildUEConfig(t, map[string]tftypes.Value{
		"principal_name": tftypes.NewValue(tftypes.String, "user@example.com"),
		"origin_id":      tftypes.NewValue(tftypes.String, "some-origin-id"),
		"origin":         tftypes.NewValue(tftypes.String, "aad"),
	})
	req := resource.ValidateConfigRequest{Config: cfg}
	resp := &resource.ValidateConfigResponse{}
	validators[0].ValidateResource(context.Background(), req, resp)

	require.True(t, resp.Diagnostics.HasError(), "expected error when both principal_name and origin_id are set")
}

// TestUserEntitlementResource_ConfigValidators_RequiresAtLeastOne verifies that
// setting neither principal_name nor origin_id produces a diagnostic error.
func TestUserEntitlementResource_ConfigValidators_RequiresAtLeastOne(t *testing.T) {
	r := NewUserEntitlementResource()
	rv, ok := r.(resource.ResourceWithConfigValidators)
	require.True(t, ok)

	validators := rv.ConfigValidators(context.Background())

	cfg := buildUEConfig(t, nil)
	req := resource.ValidateConfigRequest{Config: cfg}
	resp := &resource.ValidateConfigResponse{}
	validators[0].ValidateResource(context.Background(), req, resp)

	require.True(t, resp.Diagnostics.HasError(), "expected error when neither principal_name nor origin_id is set")
}

// TestUserEntitlementResource_ConfigValidators_OriginRequiredTogether verifies that
// setting origin without origin_id produces a diagnostic error.
func TestUserEntitlementResource_ConfigValidators_OriginRequiredTogether(t *testing.T) {
	r := NewUserEntitlementResource()
	rv, ok := r.(resource.ResourceWithConfigValidators)
	require.True(t, ok)

	validators := rv.ConfigValidators(context.Background())

	cfg := buildUEConfig(t, map[string]tftypes.Value{
		"origin": tftypes.NewValue(tftypes.String, "aad"),
	})
	req := resource.ValidateConfigRequest{Config: cfg}
	resp := &resource.ValidateConfigResponse{}
	validators[0].ValidateResource(context.Background(), req, resp)

	require.True(t, resp.Diagnostics.HasError(), "expected error when origin is set without origin_id")
}

// TestUserEntitlementResource_ConfigValidators_ValidPrincipalName verifies that
// a valid config with only principal_name passes validation.
func TestUserEntitlementResource_ConfigValidators_ValidPrincipalName(t *testing.T) {
	r := NewUserEntitlementResource()
	rv, ok := r.(resource.ResourceWithConfigValidators)
	require.True(t, ok)

	validators := rv.ConfigValidators(context.Background())

	cfg := buildUEConfig(t, map[string]tftypes.Value{
		"principal_name": tftypes.NewValue(tftypes.String, "user@example.com"),
	})
	req := resource.ValidateConfigRequest{Config: cfg}
	resp := &resource.ValidateConfigResponse{}
	validators[0].ValidateResource(context.Background(), req, resp)

	assert.False(t, resp.Diagnostics.HasError(), "expected no error for valid principal_name-only config")
}

// TestUserEntitlementResource_Schema_Defaults verifies that
// account_license_type and licensing_source have schema-level descriptions
// mentioning their default values, confirming the Default is wired.
func TestUserEntitlementResource_Schema_Defaults(t *testing.T) {
	r := NewUserEntitlementResource()
	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	altAttr, ok := schemaResp.Schema.Attributes["account_license_type"]
	require.True(t, ok, "account_license_type attribute must exist")
	require.Contains(t, altAttr.GetDescription(), "express",
		"account_license_type description should mention default value 'express'")

	lsAttr, ok := schemaResp.Schema.Attributes["licensing_source"]
	require.True(t, ok, "licensing_source attribute must exist")
	require.Contains(t, lsAttr.GetDescription(), "account",
		"licensing_source description should mention default value 'account'")
}

// TestUserEntitlementResource_ConfiguredLicenceSpellingIsPlannedAsConfigured
// holds the plan-time rule for an Optional+Computed attribute whose config is
// set: Terraform core rejects any plan value that differs from the config, so
// no plan modifier of account_license_type or licensing_source may rewrite a
// configured value, in any letter case.
func TestUserEntitlementResource_ConfiguredLicenceSpellingIsPlannedAsConfigured(t *testing.T) {
	s := uetestResourceSchema(t)
	cases := map[string][]string{
		"account_license_type": {"Express", "earlyAdopter", "STAKEHOLDER", "Basic", "express"},
		"licensing_source":     {"Account", "MSDN", "account"},
	}
	for name, values := range cases {
		attr, ok := s.Attributes[name].(schema.StringAttribute)
		require.True(t, ok, "%s is a string attribute", name)
		for _, value := range values {
			for _, state := range []types.String{types.StringNull(), types.StringValue(strings.ToLower(value))} {
				planned := types.StringValue(value)
				for _, mod := range attr.PlanModifiers {
					resp := &planmodifier.StringResponse{PlanValue: planned}
					mod.PlanModifyString(context.Background(), planmodifier.StringRequest{
						ConfigValue: types.StringValue(value),
						PlanValue:   planned,
						StateValue:  state,
					}, resp)
					planned = resp.PlanValue
				}
				require.Equal(t, value, planned.ValueString(),
					"%s configured as %q must be planned unchanged (state %v)", name, value, state)
			}
		}
	}
}

// TestUserEntitlementResource_FlattenNormalisesCase verifies that
// flattenUserEntitlementFramework writes lower-case for AccountLicenseType
// and LicensingSource regardless of what the API returns.
func TestUserEntitlementResource_FlattenNormalisesCase(t *testing.T) {
	altVal := licensing.AccountLicenseType("Express")
	lsVal := licensing.LicensingSource("Account")

	model := &userEntitlementModel{
		ID: types.StringValue("test-id"),
	}
	ue := &memberentitlementmanagement.UserEntitlement{
		AccessLevel: &licensing.AccessLevel{
			AccountLicenseType: &altVal,
			LicensingSource:    &lsVal,
		},
	}
	diags := flattenUserEntitlementFramework(context.Background(), model, ue)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "express", model.AccountLicenseType.ValueString(),
		"flattenUserEntitlementFramework should normalise AccountLicenseType to lower-case")
	assert.Equal(t, "account", model.LicensingSource.ValueString(),
		"flattenUserEntitlementFramework should normalise LicensingSource to lower-case")
}
