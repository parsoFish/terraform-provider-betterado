//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gitPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	gitPermissionsBitCreateTag   = 1
	gitPermissionsBitManageNote  = 2
	gitPermissionsBitForcePush   = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

// gitPermissionsFakes wires mocks for the namespace definition, the identity lookup and
// a scripted sequence of ACL answers.
type gitPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

func newGitPermissionsFakes(t *testing.T) *gitPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("CreateTag"), Bit: converter.Int(gitPermissionsBitCreateTag)},
			{Name: converter.String("ManageNote"), Bit: converter.Int(gitPermissionsBitManageNote)},
			{Name: converter.String("ForcePush"), Bit: converter.Int(gitPermissionsBitForcePush)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(gitPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(gitPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &gitPermissionsFakes{
		security: sec,
		client: &client.AggregatedClient{
			SecurityClient: sec,
			IdentityClient: ident,
		},
	}
}

// gitPermissionsACL builds the ACL the service returns for the test principal.
func gitPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			gitPermissionsTestDescriptor: {
				Descriptor:   converter.String(gitPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func gitPermissionsTestNamespace(t *testing.T, f *gitPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newGitPermissionsNamespace(context.Background(), f.client, gitPermissionsTestProject, gitPermissionsTestRepo, "")
	require.NoError(t, err)
	return sn
}

func TestGitPermissions_aceDetailsExposeInheritanceAndExtendedInfo(t *testing.T) {
	f := newGitPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(gitPermissionsBitCreateTag | gitPermissionsBitForcePush),
		EffectiveDeny:  converter.Int(gitPermissionsBitManageNote),
		InheritedAllow: converter.Int(gitPermissionsBitForcePush),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(gitPermissionsACL(gitPermissionsBitCreateTag, 0, ext, false), nil)

	details, err := gitPermissionsTestNamespace(t, f).GetPrincipalACEDetails(gitPermissionsTestGroup)

	require.NoError(t, err)
	require.True(t, details.ACLExists)
	require.NotNil(t, details.InheritPermissions)
	assert.False(t, *details.InheritPermissions)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["CreateTag"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["ForcePush"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Effective["ForcePush"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Deny, details.Effective["ManageNote"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Inherited["ForcePush"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Inherited["CreateTag"])
}

func TestGitPermissions_aceDetailsWithoutAnACLOrACE(t *testing.T) {
	f := newGitPermissionsFakes(t)
	gomock.InOrder(
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{{InheritPermissions: converter.Bool(true)}}, nil),
	)
	sn := gitPermissionsTestNamespace(t, f)

	none, err := sn.GetPrincipalACEDetails(gitPermissionsTestGroup)
	require.NoError(t, err)
	assert.False(t, none.ACLExists)
	assert.Len(t, none.Explicit, 3)

	empty, err := sn.GetPrincipalACEDetails(gitPermissionsTestGroup)
	require.NoError(t, err)
	assert.True(t, empty.ACLExists)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, empty.Explicit["CreateTag"])
	assert.Nil(t, empty.Effective, "no extended information was returned")
}

func gitPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func gitPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewGitPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func TestGitPermissions_importRejectsAMalformedID(t *testing.T) {
	r := gitPermissionsTestResource(t, newGitPermissionsFakes(t).client)
	sch := gitPermissionsTestSchema(t)
	for _, id := range []string{"nogroup", "repoV1/x/" + gitPermissionsTestGroup} {
		resp := resource.ImportStateResponse{State: tfsdk.State{
			Schema: sch.Schema,
			Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
		}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func gitPermissionsRunValidators(t *testing.T, vals []validator.String, value types.String, cfg map[string]tftypes.Value) bool {
	t.Helper()
	sch := gitPermissionsTestSchema(t).Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	for k, v := range cfg {
		raw[k] = v
	}
	config := tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), raw)}
	failed := false
	for _, v := range vals {
		resp := validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("branch_name"), PathExpression: path.MatchRoot("branch_name"),
			Config: config, ConfigValue: value,
		}, &resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestGitPermissions_branchNameRequiresARepository(t *testing.T) {
	sch := gitPermissionsTestSchema(t).Schema
	vals := sch.Attributes["branch_name"].(interface{ StringValidators() []validator.String }).StringValidators()

	withRepo := map[string]tftypes.Value{
		"branch_name":   tftypes.NewValue(tftypes.String, "main"),
		"repository_id": tftypes.NewValue(tftypes.String, gitPermissionsTestRepo),
	}
	withoutRepo := map[string]tftypes.Value{"branch_name": tftypes.NewValue(tftypes.String, "main")}

	assert.False(t, gitPermissionsRunValidators(t, vals, types.StringValue("main"), withRepo))
	assert.True(t, gitPermissionsRunValidators(t, vals, types.StringValue("main"), withoutRepo),
		"branch_name without repository_id must be rejected at plan time")
}
