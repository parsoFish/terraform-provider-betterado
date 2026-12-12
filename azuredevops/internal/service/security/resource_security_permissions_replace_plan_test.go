//go:build all || security

package security

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// securityPermissionsReplacePlanModifyPlan runs ModifyPlan of the resource for a plan and a prior state.
func securityPermissionsReplacePlanModifyPlan(t *testing.T, r *securityPermissionsFrameworkResource, plan, state tftypes.Value) diag.Diagnostics {
	t.Helper()
	s := securityPermissionsSchema(t).Schema
	resp := resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: s, Raw: plan}}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: plan},
		State: tfsdk.State{Schema: s, Raw: state},
	}, &resp)
	return resp.Diagnostics
}

func securityPermissionsReplacePlanNoState(t *testing.T) tftypes.Value {
	t.Helper()
	return tftypes.NewValue(securityPermissionsSchema(t).Schema.Type().TerraformType(context.Background()), nil)
}

func securityPermissionsReplacePlanWarnings(t *testing.T, diags diag.Diagnostics) []diag.Diagnostic {
	t.Helper()
	require.False(t, diags.HasError(), "the check must never fail the plan: %v", diags)
	return diags.Warnings()
}

// securityPermissionsReplacePlanOf is the plan of a create: computed attributes unknown.
func securityPermissionsReplacePlanOf(t *testing.T, mutate func(*securityPermissionsModel)) tftypes.Value {
	t.Helper()
	m := securityPermissionsPlanModel(map[string]string{"GENERIC_READ": "allow"})
	if mutate != nil {
		mutate(&m)
	}
	return securityPermissionsRaw(t, m)
}

// securityPermissionsReplacePlanHolds scripts the principal's entry on the token: READ and WRITE allowed, DELETE denied.
func securityPermissionsReplacePlanHolds(f *securityPermissionsFakeService) {
	f.principalResolves()
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(securityPermissionsACLs(1|2, 4, nil), nil).AnyTimes()
}

func TestSecurityPermissionsModifyPlan_NamesWhatAReplaceWillClear(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	securityPermissionsReplacePlanHolds(f)

	// READ is named; WRITE (allow) and DELETE (deny) are not
	warnings := securityPermissionsReplacePlanWarnings(t,
		securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "betterado_security_permissions")
	detail := warnings[0].Detail()
	assert.Contains(t, detail, securityPermissionsTestSubject, "the principal")
	assert.Contains(t, detail, securityPermissionsTestToken, "the token")
	assert.Contains(t, detail, "DELETE, GENERIC_WRITE", "the actions, sorted")
	assert.NotContains(t, detail, "GENERIC_READ", "a named action is not cleared")
	assert.Contains(t, detail, "replace = false")
}

// An entry can hold a bit the namespace has no action name for; replace = true clears it too.
func TestSecurityPermissionsModifyPlan_NamesTheBitsThatHaveNoActionName(t *testing.T) {
	t.Parallel()
	// the namespace names bits 1, 2, 4 and 8; the entry also holds allow 0x10 and deny 0x20 and 0x40
	t.Run("alongside an action that is not named in the configuration", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.principalResolves()
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(securityPermissionsACLs(1|2|0x10, 0x20|0x40, nil), nil).AnyTimes()

		warnings := securityPermissionsReplacePlanWarnings(t,
			securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))

		require.Len(t, warnings, 1)
		detail := warnings[0].Detail()
		assert.Contains(t, detail, "GENERIC_WRITE")
		assert.Contains(t, detail, "3 further bits the namespace gives no action name (1 allow bit 0x10, 2 deny bits 0x60)")
		assert.NotContains(t, detail, "GENERIC_READ", "a named action is not cleared")
	})

	t.Run("an entry that holds only such bits still warns", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.principalResolves()
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(securityPermissionsACLs(0x10, 0, nil), nil).AnyTimes()

		warnings := securityPermissionsReplacePlanWarnings(t,
			securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))

		require.Len(t, warnings, 1)
		detail := warnings[0].Detail()
		assert.Contains(t, detail, "1 bit the namespace gives no action name (1 allow bit 0x10)")
		assert.NotContains(t, detail, "further")
	})

	t.Run("bits a named action covers are not unnamed", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.principalResolves()
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(securityPermissionsACLs(1, 0, nil), nil).AnyTimes()

		assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))
	})
}

func TestSecurityPermissionsModifyPlan_AnUpdateWarnsAndAnUnchangedPlanDoesNot(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	securityPermissionsReplacePlanHolds(f)
	plan := securityPermissionsReplacePlanOf(t, nil)

	earlier := securityPermissionsReplacePlanOf(t, func(m *securityPermissionsModel) {
		m.Permissions = types.MapValueMust(types.StringType, securityPermissionsStringValues(map[string]string{"GENERIC_READ": "deny"}))
	})
	assert.Len(t, securityPermissionsReplacePlanWarnings(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, plan, earlier)), 1, "update")

	assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, plan, plan), "a plan that changes nothing")
}

func TestSecurityPermissionsModifyPlan_SilentOnDestroy(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t) // no read is scripted: a read fails the test
	destroyed := securityPermissionsReplacePlanNoState(t)

	assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, destroyed, securityPermissionsReplacePlanOf(t, nil)))
}

func TestSecurityPermissionsModifyPlan_SilentWhenReplaceIsFalse(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t) // no read is scripted: a read fails the test
	plan := securityPermissionsReplacePlanOf(t, func(m *securityPermissionsModel) { m.Replace = types.BoolValue(false) })

	assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, plan, securityPermissionsReplacePlanNoState(t)))
}

func TestSecurityPermissionsModifyPlan_SilentWhileANeededValueIsUnknown(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*securityPermissionsModel){
		"principal":    func(m *securityPermissionsModel) { m.Principal = types.StringUnknown() },
		"token":        func(m *securityPermissionsModel) { m.Token = types.StringUnknown() },
		"namespace_id": func(m *securityPermissionsModel) { m.NamespaceID = types.StringUnknown() },
		"permissions":  func(m *securityPermissionsModel) { m.Permissions = types.MapUnknown(types.StringType) },
		"replace":      func(m *securityPermissionsModel) { m.Replace = types.BoolUnknown() },
	} {
		t.Run(name, func(t *testing.T) {
			f := newSecurityPermissionsFakeService(t) // no read is scripted: a read fails the test
			plan := securityPermissionsReplacePlanOf(t, mutate)

			assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, plan, securityPermissionsReplacePlanNoState(t)))
		})
	}
}

func TestSecurityPermissionsModifyPlan_SilentWhenNothingWouldBeCleared(t *testing.T) {
	t.Parallel()
	for name, perms := range map[string]map[string]string{
		"every held action is named":           {"GENERIC_READ": "allow", "GENERIC_WRITE": "deny", "DELETE": "allow"},
		"a held action is named as notset too": {"GENERIC_READ": "notset", "GENERIC_WRITE": "notset", "DELETE": "notset"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSecurityPermissionsFakeService(t)
			securityPermissionsReplacePlanHolds(f)
			plan := securityPermissionsReplacePlanOf(t, func(m *securityPermissionsModel) {
				m.Permissions = types.MapValueMust(types.StringType, securityPermissionsStringValues(perms))
			})

			assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, plan, securityPermissionsReplacePlanNoState(t)))
		})
	}

	t.Run("the principal has no entry on the token", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.principalResolves()
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

		assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))
	})
}

func TestSecurityPermissionsModifyPlan_AFailedReadIsAWarningNotAnError(t *testing.T) {
	t.Parallel()
	cases := map[string]func(f *securityPermissionsFakeService){
		"the entry cannot be read": func(f *securityPermissionsFakeService) {
			f.principalResolves()
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
		},
		"the principal cannot be resolved": func(f *securityPermissionsFakeService) {
			f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, securityPermissionsStatusErr(http.StatusServiceUnavailable))
		},
		"the principal is not known": func(f *securityPermissionsFakeService) {
			f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
		},
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSecurityPermissionsFakeService(t)
			script(f)

			warnings := securityPermissionsReplacePlanWarnings(t,
				securityPermissionsReplacePlanModifyPlan(t, f.resource, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))

			require.Len(t, warnings, 1)
			assert.Contains(t, warnings[0].Summary(), "Could not check")
			assert.Contains(t, warnings[0].Summary(), "betterado_security_permissions")
			assert.Contains(t, warnings[0].Detail(), securityPermissionsTestSubject)
		})
	}
}

func TestSecurityPermissionsModifyPlan_AProviderWithoutAClientChecksNothing(t *testing.T) {
	t.Parallel()
	r := &securityPermissionsFrameworkResource{}

	assert.Empty(t, securityPermissionsReplacePlanModifyPlan(t, r, securityPermissionsReplacePlanOf(t, nil), securityPermissionsReplacePlanNoState(t)))
}

// The replace attribute is described in the words of the twenty resources of the permissions package.
func TestSecurityPermissionsSchema_ReplaceSaysWhatIsCleared(t *testing.T) {
	t.Parallel()
	replace := securityPermissionsSchema(t).Schema.Attributes["replace"]

	assert.Equal(t,
		"When true (the default) permissions the principal holds on this token that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
		replace.GetDescription())
}
