//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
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
