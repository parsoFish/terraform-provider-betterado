//go:build all || security

package security

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	securityPermissionsTestToken      = "$PROJECT:vstfs:///Classification/TeamProject/00000000-0000-0000-0000-000000000042"
	securityPermissionsTestSubject    = "vssgp.Fabrikam-Readers"
	securityPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
)

var (
	securityPermissionsTestNamespace = uuid.MustParse("52d39943-cb85-4d7f-8fa8-c6baac873819")
	securityPermissionsTestActions   = map[string]int{"GENERIC_READ": 1, "GENERIC_WRITE": 2, "DELETE": 4, "MANAGE_PROPERTIES": 8}
	securityPermissionsFastConverge  = securityPermissionsConverge{timeout: time.Second, interval: time.Millisecond, stableReads: 2}
)

func TestSecurityPermissionsBits(t *testing.T) {
	t.Parallel()
	allow, deny, err := securityPermissionsBits(map[string]string{
		"GENERIC_READ": "Allow", "GENERIC_WRITE": "DENY", "DELETE": "NotSet",
	}, securityPermissionsTestActions)
	require.NoError(t, err)
	assert.Equal(t, 1, allow)
	assert.Equal(t, 2, deny)

	_, _, err = securityPermissionsBits(map[string]string{"NOPE": "allow"}, securityPermissionsTestActions)
	assert.ErrorContains(t, err, "NOPE")
	_, _, err = securityPermissionsBits(map[string]string{"DELETE": "maybe"}, securityPermissionsTestActions)
	assert.ErrorContains(t, err, "maybe")
}

func TestSecurityPermissionsDeclaredKeepsTheSpellingOfAMatchingValue(t *testing.T) {
	t.Parallel()
	snap := securityPermissionsSnapshot{Found: true, Allow: 1, Deny: 2}
	got, err := securityPermissionsDeclared(map[string]string{
		"GENERIC_READ": "Allow", "GENERIC_WRITE": "deny", "DELETE": "NOTSET", "MANAGE_PROPERTIES": "allow",
	}, snap, securityPermissionsTestActions)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"GENERIC_READ": "Allow", "GENERIC_WRITE": "deny", "DELETE": "NOTSET", "MANAGE_PROPERTIES": "notset",
	}, got, "a differing value is reported as read, a case-only difference is not a diff")

	_, err = securityPermissionsDeclared(map[string]string{"NOPE": "allow"}, snap, securityPermissionsTestActions)
	assert.Error(t, err)
}

func TestSecurityPermissionsFromBitsListsOnlyGrantedActions(t *testing.T) {
	t.Parallel()
	got := securityPermissionsFromBits(1|4, 2, securityPermissionsTestActions)
	assert.Equal(t, map[string]string{"GENERIC_READ": "allow", "DELETE": "allow", "GENERIC_WRITE": "deny"}, got)
	assert.Empty(t, securityPermissionsFromBits(0, 0, securityPermissionsTestActions))
}

func TestParseSecurityPermissionsImportID(t *testing.T) {
	t.Parallel()
	ns := securityPermissionsTestNamespace.String()
	gotNS, token, principal, err := parseSecurityPermissionsImportID(ns + "/" + securityPermissionsTestToken + "/" + securityPermissionsTestSubject)
	require.NoError(t, err)
	assert.Equal(t, ns, gotNS)
	assert.Equal(t, securityPermissionsTestToken, token, "the token keeps its own slashes")
	assert.Equal(t, securityPermissionsTestSubject, principal)

	for _, bad := range []string{"", ns, ns + "/tok", ns + "//p", ns + "/tok/", "not-a-uuid/tok/p", "/tok/p"} {
		_, _, _, err := parseSecurityPermissionsImportID(bad)
		assert.Errorf(t, err, "%q must be rejected", bad)
	}
}

func TestWaitForSecurityPermissions(t *testing.T) {
	t.Parallel()
	settled := func(s securityPermissionsSnapshot) bool { return s.Allow == 1 }

	t.Run("stale reads are waited out and a flapping read resets the stable count", func(t *testing.T) {
		reads := []int{0, 1, 0, 1, 1}
		calls := 0
		_, err := waitForSecurityPermissions(context.Background(), securityPermissionsFastConverge, "x",
			func(context.Context) (securityPermissionsSnapshot, error) {
				s := securityPermissionsSnapshot{Allow: reads[calls]}
				calls++
				return s, nil
			}, settled)
		require.NoError(t, err)
		assert.Equal(t, len(reads), calls)
	})
	t.Run("a deadline is an error, never a silent success", func(t *testing.T) {
		cfg := securityPermissionsConverge{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
		_, err := waitForSecurityPermissions(context.Background(), cfg, "the permissions to be served",
			func(context.Context) (securityPermissionsSnapshot, error) { return securityPermissionsSnapshot{}, nil }, settled)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "timed out")
		assert.Contains(t, err.Error(), "the permissions to be served")
	})
	t.Run("a read error and a cancelled context stop the wait", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := waitForSecurityPermissions(context.Background(), securityPermissionsFastConverge, "x",
			func(context.Context) (securityPermissionsSnapshot, error) { return securityPermissionsSnapshot{}, boom }, settled)
		assert.ErrorIs(t, err, boom)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = waitForSecurityPermissions(ctx, securityPermissionsConverge{timeout: time.Minute, interval: 10 * time.Millisecond, stableReads: 2}, "x",
			func(context.Context) (securityPermissionsSnapshot, error) { return securityPermissionsSnapshot{}, nil }, settled)
		assert.ErrorIs(t, err, context.Canceled)
	})
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestSecurityPermissionsSchemaAcceptsAnyCaseAndRejectsUnknownValues(t *testing.T) {
	t.Parallel()
	r := &securityPermissionsFrameworkResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	attr, ok := schemaResp.Schema.Attributes["permissions"]
	require.True(t, ok)

	validators := attr.(interface{ MapValidators() []validator.Map }).MapValidators()
	require.NotEmpty(t, validators)

	run := func(values map[string]string) bool {
		m, diags := types.MapValueFrom(context.Background(), types.StringType, values)
		require.False(t, diags.HasError())
		resp := &validator.MapResponse{}
		for _, v := range validators {
			v.ValidateMap(context.Background(), validator.MapRequest{ConfigValue: m}, resp)
		}
		return resp.Diagnostics.HasError()
	}
	assert.False(t, run(map[string]string{"A": "allow", "B": "Deny", "C": "NOTSET"}))
	assert.True(t, run(map[string]string{"A": "maybe"}))
	assert.True(t, run(map[string]string{"A": ""}))
}

// ── resource ──────────────────────────────────────────────────────────────────

type securityPermissionsFakeService struct {
	t        *testing.T
	security *azdosdkmocks.MockSecurityClient
	identity *azdosdkmocks.MockIdentityClient
	resource *securityPermissionsFrameworkResource
}

func newSecurityPermissionsFakeService(t *testing.T) *securityPermissionsFakeService {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &securityPermissionsFakeService{
		t:        t,
		security: azdosdkmocks.NewMockSecurityClient(ctrl),
		identity: azdosdkmocks.NewMockIdentityClient(ctrl),
	}
	f.resource = &securityPermissionsFrameworkResource{
		client:   &client.AggregatedClient{SecurityClient: f.security, IdentityClient: f.identity, Ctx: context.Background()},
		converge: &securityPermissionsFastConverge,
	}
	f.security.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QuerySecurityNamespacesArgs) (*[]security.SecurityNamespaceDescription, error) {
			actions := []security.ActionDefinition{}
			for name, bit := range securityPermissionsTestActions {
				actions = append(actions, security.ActionDefinition{Name: stringPtr(name), Bit: intPtr(bit)})
			}
			return &[]security.SecurityNamespaceDescription{{Actions: &actions}}, nil
		},
	).AnyTimes()
	return f
}

func stringPtr(s string) *string { return &s }
func intPtr(i int) *int          { return &i }

func (f *securityPermissionsFakeService) principalResolves() {
	f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
		Descriptor:        stringPtr(securityPermissionsTestDescriptor),
		SubjectDescriptor: stringPtr(securityPermissionsTestSubject),
	}}, nil).AnyTimes()
}

func securityPermissionsACLs(allow, deny int, extended *security.AceExtendedInformation) *[]security.AccessControlList {
	inherit := true
	return &[]security.AccessControlList{{
		Token:              stringPtr(securityPermissionsTestToken),
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			securityPermissionsTestDescriptor: {Descriptor: stringPtr(securityPermissionsTestDescriptor), Allow: &allow, Deny: &deny, ExtendedInfo: extended},
		},
	}}
}

func securityPermissionsStatusErr(code int) error {
	return azuredevops.WrappedError{StatusCode: &code, Message: stringPtr("service said no")}
}

func securityPermissionsSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&securityPermissionsFrameworkResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp
}

func securityPermissionsRaw(t *testing.T, model securityPermissionsModel) tftypes.Value {
	t.Helper()
	s := securityPermissionsSchema(t).Schema
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state.Raw
}

func securityPermissionsTestModel(permissions map[string]string, replace bool) securityPermissionsModel {
	return securityPermissionsModel{
		ID:                   types.StringValue(securityPermissionsTestNamespace.String() + "/" + securityPermissionsTestToken + "/" + securityPermissionsTestSubject),
		NamespaceID:          types.StringValue(securityPermissionsTestNamespace.String()),
		Token:                types.StringValue(securityPermissionsTestToken),
		Principal:            types.StringValue(securityPermissionsTestSubject),
		Permissions:          types.MapValueMust(types.StringType, securityPermissionsStringValues(permissions)),
		Replace:              types.BoolValue(replace),
		InheritPermissions:   types.BoolValue(true),
		EffectivePermissions: types.MapValueMust(types.StringType, nil),
		InheritedPermissions: types.MapValueMust(types.StringType, nil),
		Timeouts:             securityPermissionsNullTimeouts(),
	}
}

func securityPermissionsPlanModel(permissions map[string]string) securityPermissionsModel {
	m := securityPermissionsTestModel(permissions, true)
	m.ID = types.StringUnknown()
	m.InheritPermissions = types.BoolUnknown()
	m.EffectivePermissions = types.MapUnknown(types.StringType)
	m.InheritedPermissions = types.MapUnknown(types.StringType)
	return m
}

func TestSecurityPermissionsCreate_StaleReadsAreWaitedOutAndStateIsTheWrite(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()

	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			assert.Equal(t, securityPermissionsTestNamespace, *args.SecurityNamespaceId)
			return &[]security.AccessControlEntry{}, nil
		},
	)

	// The service serves an ACE without the write on the first reads, then the write.
	var reads int32
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			if atomic.AddInt32(&reads, 1) <= 3 {
				return securityPermissionsACLs(0, 0, nil), nil
			}
			return securityPermissionsACLs(1, 2, &security.AceExtendedInformation{
				EffectiveAllow: intPtr(1 | 8), EffectiveDeny: intPtr(2), InheritedAllow: intPtr(8), InheritedDeny: intPtr(0),
			}), nil
		},
	).AnyTimes()

	s := securityPermissionsSchema(t).Schema
	plan := securityPermissionsRaw(t, securityPermissionsPlanModel(map[string]string{"GENERIC_READ": "Allow", "GENERIC_WRITE": "deny"}))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	f.resource.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: plan}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got securityPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.GreaterOrEqual(t, atomic.LoadInt32(&reads), int32(5), "the stale reads were polled past")
	assert.True(t, got.InheritPermissions.ValueBool())
	assert.Equal(t, securityPermissionsTestNamespace.String()+"/"+securityPermissionsTestToken+"/"+securityPermissionsTestSubject, got.ID.ValueString())

	effective := map[string]string{}
	require.False(t, got.EffectivePermissions.ElementsAs(context.Background(), &effective, false).HasError())
	assert.Equal(t, map[string]string{"GENERIC_READ": "allow", "MANAGE_PROPERTIES": "allow", "GENERIC_WRITE": "deny"}, effective)
	inherited := map[string]string{}
	require.False(t, got.InheritedPermissions.ElementsAs(context.Background(), &inherited, false).HasError())
	assert.Equal(t, map[string]string{"MANAGE_PROPERTIES": "allow"}, inherited)
}

func TestSecurityPermissionsCreate_NeverServedWriteIsAnErrorNotASuccess(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.resource.converge = &securityPermissionsConverge{timeout: 30 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	f.principalResolves()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(securityPermissionsACLs(0, 0, nil), nil).AnyTimes()

	s := securityPermissionsSchema(t).Schema
	plan := securityPermissionsRaw(t, securityPermissionsPlanModel(map[string]string{"GENERIC_READ": "allow"}))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	f.resource.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: plan}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func securityPermissionsRead(t *testing.T, f *securityPermissionsFakeService, model securityPermissionsModel) (*resource.ReadResponse, securityPermissionsModel) {
	t.Helper()
	s := securityPermissionsSchema(t).Schema
	raw := securityPermissionsRaw(t, model)
	resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	f.resource.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	var got securityPermissionsModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestSecurityPermissionsRead_NoACEReadsAsNotsetAndStaysInState(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	resp, got := securityPermissionsRead(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "notset", "DELETE": "NotSet"}, true))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Raw.IsNull(), "an all-notset configuration has no ACE and must not be recreated every plan")
	perms := map[string]string{}
	require.False(t, got.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"GENERIC_READ": "notset", "DELETE": "NotSet"}, perms)
}

func TestSecurityPermissionsRead_IdentityErrors(t *testing.T) {
	t.Parallel()
	t.Run("a principal the service does not know removes the resource", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
		resp, _ := securityPermissionsRead(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a 404 from the identity service removes the resource", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, securityPermissionsStatusErr(http.StatusNotFound))
		resp, _ := securityPermissionsRead(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(code)+" is an error and keeps the resource", func(t *testing.T) {
			f := newSecurityPermissionsFakeService(t)
			f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, securityPermissionsStatusErr(code))
			resp, _ := securityPermissionsRead(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull())
		})
	}
	t.Run("an inactive identity is an error and keeps the resource", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		inactive := false
		f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{{
			Descriptor: stringPtr(securityPermissionsTestDescriptor), IsActive: &inactive,
		}}, nil)
		resp, _ := securityPermissionsRead(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestSecurityPermissionsRead_ImportAdoptsTheACE(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(securityPermissionsACLs(1|4, 2, nil), nil)

	model := securityPermissionsTestModel(nil, true)
	model.Permissions = types.MapNull(types.StringType)
	resp, got := securityPermissionsRead(t, f, model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	perms := map[string]string{}
	require.False(t, got.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"GENERIC_READ": "allow", "DELETE": "allow", "GENERIC_WRITE": "deny"}, perms)
}

func TestSecurityPermissionsRead_ImportOfAnAbsentACEIsRefused(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	model := securityPermissionsTestModel(nil, true)
	model.Permissions = types.MapNull(types.StringType)
	resp, _ := securityPermissionsRead(t, f, model)
	assert.True(t, resp.State.Raw.IsNull(), "nothing to import: the framework reports the object as non-existent")
}

func securityPermissionsDelete(t *testing.T, f *securityPermissionsFakeService, model securityPermissionsModel) *resource.DeleteResponse {
	t.Helper()
	s := securityPermissionsSchema(t).Schema
	raw := securityPermissionsRaw(t, model)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	f.resource.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	return resp
}

func TestSecurityPermissionsDelete_ClearsTheManagedBitsWithoutTheRemoveCall(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()
	var cleared int32
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			if atomic.LoadInt32(&cleared) == 1 {
				return securityPermissionsACLs(0, 0, nil), nil
			}
			return securityPermissionsACLs(1, 2, nil), nil
		},
	).AnyTimes()
	// RemoveAccessControlEntries is deliberately not expected: the service only
	// zeroes the entry and refuses (false) to remove an empty one.
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			ace := (*container.AccessControlEntries)[0]
			assert.Equal(t, 0, *ace.Allow)
			assert.Equal(t, 0, *ace.Deny)
			atomic.StoreInt32(&cleared, 1)
			return &[]security.AccessControlEntry{}, nil
		},
	)

	resp := securityPermissionsDelete(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow", "GENERIC_WRITE": "deny"}, true))
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestSecurityPermissionsDelete_KeepsBitsTheResourceDoesNotManage(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.principalResolves()
	var written int32
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			if atomic.LoadInt32(&written) == 1 {
				return securityPermissionsACLs(8, 0, nil), nil
			}
			return securityPermissionsACLs(1|8, 0, nil), nil
		},
	).AnyTimes()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			ace := (*container.AccessControlEntries)[0]
			assert.Equal(t, 8, *ace.Allow, "only the managed bit is cleared")
			assert.False(t, *container.Merge)
			atomic.StoreInt32(&written, 1)
			return &[]security.AccessControlEntry{}, nil
		},
	)

	resp := securityPermissionsDelete(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, false))
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestSecurityPermissionsDelete_IdentityErrors(t *testing.T) {
	t.Parallel()
	t.Run("a principal the service does not know has nothing left to remove", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil)
		resp := securityPermissionsDelete(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
		assert.False(t, resp.Diagnostics.HasError())
	})
	t.Run("any other failure is surfaced and nothing is dropped", func(t *testing.T) {
		f := newSecurityPermissionsFakeService(t)
		f.identity.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(nil, securityPermissionsStatusErr(http.StatusServiceUnavailable))
		resp := securityPermissionsDelete(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, true))
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestSecurityPermissionsDelete_ManagedBitsThatNeverClearAreATimeoutError(t *testing.T) {
	t.Parallel()
	f := newSecurityPermissionsFakeService(t)
	f.resource.converge = &securityPermissionsConverge{timeout: 30 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	f.principalResolves()
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(securityPermissionsACLs(1|8, 0, nil), nil).AnyTimes()
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlEntry{}, nil)

	resp := securityPermissionsDelete(t, f, securityPermissionsTestModel(map[string]string{"GENERIC_READ": "allow"}, false))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
}

func securityPermissionsStringValues(values map[string]string) map[string]attr.Value {
	out := make(map[string]attr.Value, len(values))
	for k, v := range values {
		out[k] = types.StringValue(v)
	}
	return out
}
