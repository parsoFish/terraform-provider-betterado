//go:build all || utils || namespaces_principal_permissions

package utils

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	principalPermsDescriptor        = "Microsoft.TeamFoundation.Identity;S-1-9-1-1"
	principalPermsSubjectDescriptor = "vssgp.Uy0xLTktMS0x"
)

func principalPermsStrPtr(s string) *string { return &s }

func principalPermsIntPtr(i int) *int { return &i }

// principalPermsNamespace builds a SecurityNamespace whose clients are mocks returning
// the given namespace actions, identities and ACL.
func principalPermsNamespace(t *testing.T, actions []security.ActionDefinition, identities *[]identity.Identity, acls *[]security.AccessControlList) *SecurityNamespace {
	t.Helper()
	ctrl := gomock.NewController(t)
	securityClient := azdosdkmocks.NewMockSecurityClient(ctrl)
	identityClient := azdosdkmocks.NewMockIdentityClient(ctrl)

	nsID := uuid.New()
	securityClient.EXPECT().
		QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &actions}}, nil).
		AnyTimes()
	securityClient.EXPECT().
		QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(acls, nil).
		AnyTimes()
	identityClient.EXPECT().
		ReadIdentities(gomock.Any(), gomock.Any()).
		Return(identities, nil).
		AnyTimes()

	return &SecurityNamespace{
		namespaceID:    nsID,
		context:        context.Background(),
		securityClient: securityClient,
		identityClient: identityClient,
		token:          "test-token",
	}
}

func principalPermsIdentities() *[]identity.Identity {
	return &[]identity.Identity{{
		Descriptor:        principalPermsStrPtr(principalPermsDescriptor),
		SubjectDescriptor: principalPermsStrPtr(principalPermsSubjectDescriptor),
	}}
}

func principalPermsActions() []security.ActionDefinition {
	return []security.ActionDefinition{
		{Name: principalPermsStrPtr("Read"), Bit: principalPermsIntPtr(1)},
		{Name: principalPermsStrPtr("Write"), Bit: principalPermsIntPtr(2)},
	}
}

func TestGetPrincipalPermissions_AclWithoutAcesDictionaryDoesNotPanic(t *testing.T) {
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{Token: principalPermsStrPtr("test-token")}})

	var (
		got *[]PrincipalPermission
		err error
	)
	require.NotPanics(t, func() {
		got, err = sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	})
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, *got)
}

func TestGetPrincipalPermissions_AceWithNullAllowAndDenyReadsAsNotSet(t *testing.T) {
	aces := map[string]security.AccessControlEntry{
		principalPermsDescriptor: {Descriptor: principalPermsStrPtr(principalPermsDescriptor)},
	}
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	var (
		got *[]PrincipalPermission
		err error
	)
	require.NotPanics(t, func() {
		got, err = sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	})
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Len(t, *got, 1)
	require.Equal(t, principalPermsSubjectDescriptor, (*got)[0].SubjectDescriptor)
	require.Equal(t, PermissionTypeValues.NotSet, (*got)[0].Permissions["Read"])
	require.Equal(t, PermissionTypeValues.NotSet, (*got)[0].Permissions["Write"])
}

func TestGetPrincipalPermissions_AceWithOnlyAllowNullDenyReadsAllowBits(t *testing.T) {
	aces := map[string]security.AccessControlEntry{
		principalPermsDescriptor: {Allow: principalPermsIntPtr(1)},
	}
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	got, err := sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	require.Equal(t, PermissionTypeValues.Allow, (*got)[0].Permissions["Read"])
	require.Equal(t, PermissionTypeValues.NotSet, (*got)[0].Permissions["Write"])
}

func TestGetPrincipalPermissions_AceWithOnlyDenyNullAllowReadsDenyBits(t *testing.T) {
	aces := map[string]security.AccessControlEntry{
		principalPermsDescriptor: {Deny: principalPermsIntPtr(2)},
	}
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	got, err := sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	require.Equal(t, PermissionTypeValues.NotSet, (*got)[0].Permissions["Read"])
	require.Equal(t, PermissionTypeValues.Deny, (*got)[0].Permissions["Write"])
}

func TestGetPrincipalPermissions_NoAclReturnsNil(t *testing.T) {
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(), &[]security.AccessControlList{})

	got, err := sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestGetPrincipalPermissions_NullIdentityListDoesNotPanic(t *testing.T) {
	sn := principalPermsNamespace(t, principalPermsActions(), nil, &[]security.AccessControlList{})

	require.NotPanics(t, func() {
		_, _ = sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	})
}

func TestGetPrincipalPermissions_NilPrincipalListDoesNotPanic(t *testing.T) {
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(), &[]security.AccessControlList{})

	require.NotPanics(t, func() {
		_, _ = sn.GetPrincipalPermissions(nil)
	})
}

func TestGetPrincipalPermissions_ActionWithoutBitIsSkipped(t *testing.T) {
	actions := append(principalPermsActions(), security.ActionDefinition{Name: principalPermsStrPtr("Broken")})
	aces := map[string]security.AccessControlEntry{
		principalPermsDescriptor: {Allow: principalPermsIntPtr(1), Deny: principalPermsIntPtr(0)},
	}
	sn := principalPermsNamespace(t, actions, principalPermsIdentities(),
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	var (
		got *[]PrincipalPermission
		err error
	)
	require.NotPanics(t, func() {
		got, err = sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
	})
	require.NoError(t, err)
	require.Len(t, *got, 1)
	require.Equal(t, PermissionTypeValues.Allow, (*got)[0].Permissions["Read"])
	require.NotContains(t, (*got)[0].Permissions, ActionName("Broken"))
}

func TestGetPrincipalPermissions_AceDescriptorUnknownToIdentityLookupFails(t *testing.T) {
	// The ACL carries an ACE for a descriptor the identity service cannot resolve
	// (empty answer): an error, not an index-out-of-range panic.
	aces := map[string]security.AccessControlEntry{
		"Microsoft.TeamFoundation.Identity;S-1-9-9-9": {Allow: principalPermsIntPtr(1), Deny: principalPermsIntPtr(0)},
	}
	sn := principalPermsNamespace(t, principalPermsActions(), &[]identity.Identity{},
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	require.NotPanics(t, func() {
		got, err := sn.GetPrincipalPermissions(&[]string{principalPermsSubjectDescriptor})
		require.Error(t, err)
		require.Nil(t, got)
	})
}

func TestRemovePrincipalPermissions_AclWithoutAcesDictionaryIsNoop(t *testing.T) {
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{Token: principalPermsStrPtr("test-token")}})

	require.NotPanics(t, func() {
		require.NoError(t, sn.RemovePrincipalPermissions(&[]string{principalPermsSubjectDescriptor}))
	})
}

func TestRemovePrincipalPermissions_PrincipalWithoutAceIsNoop(t *testing.T) {
	aces := map[string]security.AccessControlEntry{
		"Microsoft.TeamFoundation.Identity;S-1-9-9-9": {Allow: principalPermsIntPtr(1)},
	}
	// no RemoveAccessControlEntries expectation: calling it would fail the test
	sn := principalPermsNamespace(t, principalPermsActions(), principalPermsIdentities(),
		&[]security.AccessControlList{{AcesDictionary: &aces}})

	require.NotPanics(t, func() {
		require.NoError(t, sn.RemovePrincipalPermissions(&[]string{principalPermsSubjectDescriptor}))
	})
}
