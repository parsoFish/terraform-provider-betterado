//go:build all || utils || namespaces_principal_permissions

package utils

import (
	"context"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func principalACEDetailsTestNamespace(t *testing.T, identities []identity.Identity, acl *[]security.AccessControlList) (*SecurityNamespace, *azdosdkmocks.MockSecurityClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("View"), Bit: converter.Int(1)},
			{Name: converter.String("Edit"), Bit: converter.Int(2)},
			{Name: converter.String("NoBit")},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&identities, nil).AnyTimes()
	if acl != nil {
		sec.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(acl, nil).AnyTimes()
	}
	sn, err := NewSecurityNamespace(&client.AggregatedClient{Ctx: context.Background(), SecurityClient: sec, IdentityClient: ident},
		SecurityNamespaceIDValues.Library, func(*client.AggregatedClient) (string, error) { return "token", nil })
	require.NoError(t, err)
	return sn, sec
}

// An explicit deny wins over an allow of the same permission, and an action without a bit is never set.
func TestPrincipalACEDetails_denyWinsOverAllow(t *testing.T) {
	descriptor := "Microsoft.TeamFoundation.Identity;S-1"
	allow, deny := 3, 1
	sn, _ := principalACEDetailsTestNamespace(t, []identity.Identity{{Descriptor: &descriptor}}, &[]security.AccessControlList{{
		AcesDictionary: &map[string]security.AccessControlEntry{descriptor: {Descriptor: &descriptor, Allow: &allow, Deny: &deny}},
	}})

	details, err := sn.GetPrincipalACEDetails("vssgp.x")

	require.NoError(t, err)
	assert.True(t, details.PrincipalFound)
	assert.Equal(t, PermissionTypeValues.Deny, details.Explicit["View"])
	assert.Equal(t, PermissionTypeValues.Allow, details.Explicit["Edit"])
	assert.NotContains(t, details.Explicit, ActionName("NoBit"), "an action without a bit is not an action of the entry")
}

// A principal the service knows no active identity for has no entry to look for: the ACL is not read.
func TestPrincipalACEDetails_anUnknownPrincipalIsNotFound(t *testing.T) {
	sn, _ := principalACEDetailsTestNamespace(t, nil, nil)

	details, err := sn.GetPrincipalACEDetails("vssgp.unknown")

	require.NoError(t, err)
	assert.False(t, details.PrincipalFound)
	assert.False(t, details.ACLExists)
}

// A namespace bound to a request context makes its calls with that context.
func TestSecurityNamespace_withContextBindsTheCalls(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "request")
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{{Name: converter.String("View"), Bit: converter.Int(1)}}}}, nil).AnyTimes()
	seen := 0
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).DoAndReturn(
		func(got context.Context, _ identity.ReadIdentitiesArgs) (*[]identity.Identity, error) {
			seen++
			assert.Equal(t, "request", got.Value(key{}))
			return &[]identity.Identity{}, nil
		},
	)
	sn, err := NewSecurityNamespace(&client.AggregatedClient{Ctx: context.Background(), SecurityClient: sec, IdentityClient: ident},
		SecurityNamespaceIDValues.Library, func(*client.AggregatedClient) (string, error) { return "token", nil })
	require.NoError(t, err)

	_, err = sn.WithContext(ctx).GetPrincipalACEDetails("vssgp.x")

	require.NoError(t, err)
	assert.Equal(t, 1, seen)
}
