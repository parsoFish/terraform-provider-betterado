//go:build all || permissions

package permissions

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestACLPermissionsFamily_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"Read": "allow", "Write": "deny", "Delete": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"Read": "Allow", "Write": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"Read":  "Allow", // same value, configured case kept
		"Write": "deny",  // the service differs: drift is shown
	}, got)
}

func TestACLPermissionsFamily_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			sch := c.spec.resourceSchema(context.Background())
			vals := sch.Attributes["permissions"].(interface{ MapValidators() []validator.Map }).MapValidators()
			require.NotEmpty(t, vals)

			run := func(values map[string]attr.Value) bool {
				m := types.MapValueMust(types.StringType, values)
				failed := false
				for _, v := range vals {
					resp := validator.MapResponse{}
					v.ValidateMap(context.Background(), validator.MapRequest{
						Path: path.Root("permissions"), PathExpression: path.MatchRoot("permissions"), ConfigValue: m,
					}, &resp)
					failed = failed || resp.Diagnostics.HasError()
				}
				return failed
			}

			assert.False(t, run(map[string]attr.Value{"A": types.StringValue("Allow"), "B": types.StringValue("DENY"), "C": types.StringValue("NotSet")}))
			assert.True(t, run(map[string]attr.Value{"A": types.StringValue("maybe")}))
			assert.True(t, run(map[string]attr.Value{"A": types.StringValue("")}))
		})
	}
}

func aclFamilyStringAttr(t *testing.T, state tfsdk.State, name string) string {
	t.Helper()
	var v types.String
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v.ValueString()
}

func aclFamilyMapAttr(t *testing.T, state tfsdk.State, name string) types.Map {
	t.Helper()
	var v types.Map
	require.False(t, state.GetAttribute(context.Background(), path.Root(name), &v).HasError(), name)
	return v
}

func TestACLPermissionsFamily_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			ext := &security.AceExtendedInformation{
				EffectiveAllow: converter.Int(aclFamilyBitRead),
				EffectiveDeny:  converter.Int(aclFamilyBitWrite),
				InheritedAllow: converter.Int(0),
				InheritedDeny:  converter.Int(0),
			}
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(aclFamilyBitRead, aclFamilyBitWrite, ext, true), nil).AnyTimes()
			r := &aclPermissionsResource{spec: c.spec, client: f.client}
			sch := c.spec.resourceSchema(context.Background())
			resp := resource.ImportStateResponse{State: tfsdk.State{
				Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil),
			}}

			r.ImportState(context.Background(), resource.ImportStateRequest{ID: c.importID()}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, c.wantID(), aclFamilyStringAttr(t, resp.State, "id"))
			assert.Equal(t, aclFamilyGroup, aclFamilyStringAttr(t, resp.State, "principal"))
			for name, want := range c.importScope {
				assert.Equal(t, want, aclFamilyStringAttr(t, resp.State, name), name)
			}
			var replace types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("replace"), &replace).HasError())
			assert.True(t, replace.ValueBool())
			var inherit types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("inherit_permissions"), &inherit).HasError())
			assert.True(t, inherit.ValueBool())

			perms := map[string]string{}
			require.False(t, aclFamilyMapAttr(t, resp.State, "permissions").ElementsAs(context.Background(), &perms, false).HasError())
			assert.Equal(t, map[string]string{"Read": "allow", "Write": "deny"}, perms, "not set permissions are not adopted")
			assert.Len(t, aclFamilyMapAttr(t, resp.State, "effective_permissions").Elements(), 3)
			assert.Len(t, aclFamilyMapAttr(t, resp.State, "inherited_permissions").Elements(), 3)
		})
	}
}

func TestACLPermissionsFamily_dataSourceReadsExplicitInheritedAndEffective(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			ext := &security.AceExtendedInformation{
				EffectiveAllow: converter.Int(aclFamilyBitRead | aclFamilyBitDelete),
				EffectiveDeny:  converter.Int(0),
				InheritedAllow: converter.Int(aclFamilyBitDelete),
				InheritedDeny:  converter.Int(0),
			}
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(aclFamilyBitRead, 0, ext, true), nil).AnyTimes()

			resp := aclFamilyDataSourceRead(t, c, f)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, c.wantID(), aclFamilyStringAttr(t, resp.State, "id"))
			var inherit types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("inherit_permissions"), &inherit).HasError())
			assert.True(t, inherit.ValueBool())
			assert.Equal(t, types.StringValue("allow"), aclFamilyMapAttr(t, resp.State, "permissions").Elements()["Read"])
			assert.Equal(t, types.StringValue("notset"), aclFamilyMapAttr(t, resp.State, "permissions").Elements()["Delete"])
			assert.Equal(t, types.StringValue("allow"), aclFamilyMapAttr(t, resp.State, "effective_permissions").Elements()["Delete"])
			assert.Equal(t, types.StringValue("allow"), aclFamilyMapAttr(t, resp.State, "inherited_permissions").Elements()["Delete"])
		})
	}
}

func aclFamilyRead(t *testing.T, c aclFamilyCase, f *aclFamilyFakes, perms map[string]string) resource.ReadResponse {
	t.Helper()
	state := aclPermissionsTestState(t, c.spec, c.scope, perms)
	resp := resource.ReadResponse{State: state}
	(&aclPermissionsResource{spec: c.spec, client: f.client}).Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	return resp
}

func TestACLPermissionsFamily_readFillsTheComputedACLDetails(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			ext := &security.AceExtendedInformation{
				EffectiveAllow: converter.Int(aclFamilyBitRead | aclFamilyBitDelete),
				EffectiveDeny:  converter.Int(aclFamilyBitWrite),
				InheritedAllow: converter.Int(aclFamilyBitDelete),
				InheritedDeny:  converter.Int(0),
			}
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(aclFamilyBitRead, 0, ext, false), nil).AnyTimes()

			resp := aclFamilyRead(t, c, f, map[string]string{"Read": "Allow", "Write": "deny"})

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var inherit types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("inherit_permissions"), &inherit).HasError())
			assert.False(t, inherit.IsNull())
			assert.False(t, inherit.ValueBool())
			perms := aclFamilyMapAttr(t, resp.State, "permissions").Elements()
			assert.Equal(t, types.StringValue("Allow"), perms["Read"], "the configured letter case is kept")
			assert.Equal(t, types.StringValue("notset"), perms["Write"], "drift is shown")
			effective := aclFamilyMapAttr(t, resp.State, "effective_permissions").Elements()
			assert.Equal(t, types.StringValue("deny"), effective["Write"])
			assert.Equal(t, types.StringValue("allow"), effective["Delete"])
			inherited := aclFamilyMapAttr(t, resp.State, "inherited_permissions").Elements()
			assert.Equal(t, types.StringValue("allow"), inherited["Delete"])
			assert.Equal(t, types.StringValue("notset"), inherited["Read"])
		})
	}
}

func TestACLPermissionsFamily_readKeepsAnAllNotSetResourceWithoutAnACL(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(&[]security.AccessControlList{}, nil).AnyTimes()

			resp := aclFamilyRead(t, c, f, map[string]string{"Read": "notset"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, resp.State.Raw.IsNull(), "an ACL cannot be missing for permissions that are all not set")

			resp = aclFamilyRead(t, c, f, map[string]string{"Read": "allow"})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "an allow with no ACL is gone")
		})
	}
}

func TestACLPermissionsFamily_readReportsAFailedACLLookup(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

			resp := aclFamilyRead(t, c, f, map[string]string{"Read": "allow"})

			require.True(t, resp.Diagnostics.HasError(), "an error that is not a missing ACL is never swallowed")
			assert.False(t, resp.State.Raw.IsNull())
		})
	}
}

func aclFamilyDataSourceRead(t *testing.T, c aclFamilyCase, f *aclFamilyFakes) datasource.ReadResponse {
	t.Helper()
	ds := c.dataSource()
	var cfgResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	for name, value := range c.scope {
		raw[name] = tftypes.NewValue(tftypes.String, value)
	}
	raw["principal"] = tftypes.NewValue(tftypes.String, aclFamilyGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)
	return resp
}

func TestACLPermissionsFamily_dataSourceWithoutACLIsAllNotSet(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()

			resp := aclFamilyDataSourceRead(t, c, f)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var inherit types.Bool
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("inherit_permissions"), &inherit).HasError())
			assert.True(t, inherit.IsNull())
			assert.True(t, aclFamilyMapAttr(t, resp.State, "effective_permissions").IsNull())
			assert.Equal(t, types.StringValue("notset"), aclFamilyMapAttr(t, resp.State, "permissions").Elements()["Read"])
		})
	}
}

func TestACLPermissionsFamily_dataSourceReportsAFailedLookup(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

			require.True(t, aclFamilyDataSourceRead(t, c, f).Diagnostics.HasError())
		})
	}
}
