//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestACLPermissionsFamily_waitSurvivesAStaleRead(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			gomock.InOrder(
				// the write is not visible yet
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(aclFamilyACL(0, 0, nil, true), nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(aclFamilyACL(aclFamilyBitRead, aclFamilyBitDelete, nil, true), nil),
			)
			want := map[securityhelper.ActionName]securityhelper.PermissionType{
				"Read":   securityhelper.PermissionTypeValues.Allow,
				"Delete": securityhelper.PermissionTypeValues.Deny,
			}

			details, err := aclPermissionsWait(context.Background(), f.namespace(t, c),
				aclFamilyGroup, want, false, time.Second, time.Millisecond)

			require.NoError(t, err)
			assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["Read"])
		})
	}
}

// A deadline that passes must fail, not report success.
func TestACLPermissionsFamily_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(0, 0, nil, true), nil).AnyTimes()
			want := map[securityhelper.ActionName]securityhelper.PermissionType{"Read": securityhelper.PermissionTypeValues.Allow}

			_, err := aclPermissionsWait(context.Background(), f.namespace(t, c),
				aclFamilyGroup, want, false, 30*time.Millisecond, time.Millisecond)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "timed out")
			assert.Contains(t, err.Error(), "Read")
		})
	}
}

func TestACLPermissionsFamily_waitHonoursACancelledContext(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(0, 0, nil, true), nil).AnyTimes()
			sn := f.namespace(t, c)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			_, err := aclPermissionsWait(ctx, sn, aclFamilyGroup,
				map[securityhelper.ActionName]securityhelper.PermissionType{"Read": securityhelper.PermissionTypeValues.Allow},
				false, time.Minute, time.Millisecond)

			require.ErrorIs(t, err, context.Canceled)
		})
	}
}

func TestACLPermissionsFamily_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			gomock.InOrder(
				// the named permission is set, the unmanaged Delete has not been cleared yet
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(aclFamilyACL(aclFamilyBitRead|aclFamilyBitDelete, 0, nil, true), nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(aclFamilyACL(aclFamilyBitRead, 0, nil, true), nil),
			)
			want := map[securityhelper.ActionName]securityhelper.PermissionType{"Read": securityhelper.PermissionTypeValues.Allow}

			details, err := aclPermissionsWait(context.Background(), f.namespace(t, c),
				aclFamilyGroup, want, true, time.Second, time.Millisecond)

			require.NoError(t, err)
			assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Delete"])
		})
	}
}

// replace = true used to keep the bits the configuration does not name, because the ACE was seeded
// from the existing one; it now drops them, and merge keeps them.
func TestACLPermissionsFamily_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		for _, tc := range []struct {
			name          string
			replace       bool
			dropUnmanaged bool
			wantAllow     int
			wantMerge     bool
		}{
			// Delete is set on the ACE and not named by the config.
			{"replace drops it", true, true, aclFamilyBitRead, false},
			{"replace without drop keeps it", true, false, aclFamilyBitRead | aclFamilyBitDelete, false},
			{"merge keeps it", false, true, aclFamilyBitRead | aclFamilyBitDelete, true},
		} {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				f := newAclFamilyFakes(t, c)
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(aclFamilyACL(aclFamilyBitDelete, 0, nil, true), nil)
				var posted security.AccessControlEntry
				var merge bool
				aclFamilyCaptureWrite(f, &posted, &merge)

				err := f.namespace(t, c).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
					Replace:       tc.replace,
					DropUnmanaged: tc.dropUnmanaged,
					PrincipalPermission: securityhelper.PrincipalPermission{
						SubjectDescriptor: aclFamilyGroup,
						Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"Read": securityhelper.PermissionTypeValues.Allow},
					},
				}})

				require.NoError(t, err)
				assert.Equal(t, tc.wantAllow, *posted.Allow)
				assert.Equal(t, tc.wantMerge, merge)
			})
		}
	}
}

func TestACLPermissionsFamily_aceDetailsExposeInheritanceAndExtendedInfo(t *testing.T) {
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
				Return(aclFamilyACL(aclFamilyBitRead, 0, ext, false), nil)

			details, err := f.namespace(t, c).GetPrincipalACEDetails(aclFamilyGroup)

			require.NoError(t, err)
			require.True(t, details.ACLExists)
			require.NotNil(t, details.InheritPermissions)
			assert.False(t, *details.InheritPermissions)
			assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["Read"])
			assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Delete"])
			assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Effective["Delete"])
			assert.Equal(t, securityhelper.PermissionTypeValues.Deny, details.Effective["Write"])
			assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Inherited["Delete"])
			assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Inherited["Read"])
		})
	}
}

func TestACLPermissionsFamily_aceDetailsWithoutAnACLOrACE(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			gomock.InOrder(
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(&[]security.AccessControlList{}, nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(&[]security.AccessControlList{{InheritPermissions: converter.Bool(true)}}, nil),
			)
			sn := f.namespace(t, c)

			none, err := sn.GetPrincipalACEDetails(aclFamilyGroup)
			require.NoError(t, err)
			assert.False(t, none.ACLExists)
			assert.Len(t, none.Explicit, 3)

			empty, err := sn.GetPrincipalACEDetails(aclFamilyGroup)
			require.NoError(t, err)
			assert.True(t, empty.ACLExists)
			assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, empty.Explicit["Read"])
			assert.Nil(t, empty.Effective, "no extended information was returned")
		})
	}
}

func TestACLPermissionsFamily_deleteClearsTheManagedPermissions(t *testing.T) {
	for _, c := range aclFamilyCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(aclFamilyACL(aclFamilyBitRead|aclFamilyBitDelete, aclFamilyBitWrite, nil, true), nil).AnyTimes()
			var posted security.AccessControlEntry
			var merge bool
			aclFamilyCaptureWrite(f, &posted, &merge)
			state := aclPermissionsTestState(t, c.spec, c.scope, map[string]string{"Read": "allow", "Write": "deny"})

			resp := resource.DeleteResponse{State: state}
			(&aclPermissionsResource{spec: c.spec, client: f.client}).Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, aclFamilyBitDelete, *posted.Allow, "only the managed permissions are cleared")
			assert.Zero(t, *posted.Deny)
			assert.False(t, merge)
		})
	}
}
