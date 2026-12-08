//go:build all || permissions

package permissions

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

type gitPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	RepositoryID         types.String   `tfsdk:"repository_id"`
	BranchName           types.String   `tfsdk:"branch_name"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type gitPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	RepositoryID         types.String `tfsdk:"repository_id"`
	BranchName           types.String `tfsdk:"branch_name"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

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
			Ctx:            context.Background(),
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
	sn, err := newGitPermissionsNamespace(f.client, gitPermissionsTestProject, gitPermissionsTestRepo, "")
	require.NoError(t, err)
	return sn
}

func TestGitPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newGitPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(gitPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(gitPermissionsACL(gitPermissionsBitCreateTag, gitPermissionsBitManageNote, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"CreateTag":  securityhelper.PermissionTypeValues.Allow,
		"ManageNote": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), gitPermissionsTestNamespace(t, f),
		gitPermissionsTestGroup, want, false, time.Second, time.Millisecond, gitPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["CreateTag"])
}

func TestGitPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newGitPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(gitPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"CreateTag": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), gitPermissionsTestNamespace(t, f),
		gitPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, gitPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "CreateTag")
}

func TestGitPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newGitPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(gitPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, gitPermissionsTestNamespace(t, f), gitPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"CreateTag": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, gitPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestGitPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newGitPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged ForcePush has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(gitPermissionsACL(gitPermissionsBitCreateTag|gitPermissionsBitForcePush, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(gitPermissionsACL(gitPermissionsBitCreateTag, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"CreateTag": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), gitPermissionsTestNamespace(t, f),
		gitPermissionsTestGroup, want, true, time.Second, time.Millisecond, gitPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["ForcePush"])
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

// gitPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func gitPermissionsCaptureWrite(f *gitPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			*posted = (*container.AccessControlEntries)[0]
			*merge = *container.Merge
			return &[]security.AccessControlEntry{}, nil
		})
}

func TestGitPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// ForcePush is set on the ACE and not named by the config.
		{"replace drops it", true, true, gitPermissionsBitCreateTag, false},
		{"replace without drop keeps it", true, false, gitPermissionsBitCreateTag | gitPermissionsBitForcePush, false},
		{"merge keeps it", false, true, gitPermissionsBitCreateTag | gitPermissionsBitForcePush, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGitPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(gitPermissionsACL(gitPermissionsBitForcePush, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			gitPermissionsCaptureWrite(f, &posted, &merge)

			err := gitPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: gitPermissionsTestGroup,
					Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"CreateTag": securityhelper.PermissionTypeValues.Allow},
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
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

func TestGitPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newGitPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(gitPermissionsBitCreateTag),
		EffectiveDeny:  converter.Int(gitPermissionsBitManageNote),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(gitPermissionsACL(gitPermissionsBitCreateTag, gitPermissionsBitManageNote, ext, true), nil)
	r := gitPermissionsTestResource(t, f.client)
	sch := gitPermissionsTestSchema(t)
	token, err := buildGitToken(gitPermissionsTestProject, gitPermissionsTestRepo, "feature/x")
	require.NoError(t, err)

	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: token + "/" + gitPermissionsTestGroup}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model gitPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, gitPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, gitPermissionsTestRepo, model.RepositoryID.ValueString())
	assert.Equal(t, "feature/x", model.BranchName.ValueString())
	assert.Equal(t, gitPermissionsTestGroup, model.Principal.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"CreateTag": "allow", "ManageNote": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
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

func TestGitPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"CreateTag": "allow", "ManageNote": "deny", "ForcePush": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"CreateTag": "Allow", "ManageNote": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"CreateTag":  "Allow", // same value, configured case kept
		"ManageNote": "deny",  // the service differs: drift is shown
	}, got)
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

func TestGitPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := gitPermissionsTestSchema(t).Schema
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
}

func TestGitPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newGitPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(gitPermissionsBitCreateTag | gitPermissionsBitForcePush),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(gitPermissionsBitForcePush),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(gitPermissionsACL(gitPermissionsBitCreateTag, 0, ext, true), nil)

	ds := NewGitPermissionsDataSource()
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
	raw["project_id"] = tftypes.NewValue(tftypes.String, gitPermissionsTestProject)
	raw["repository_id"] = tftypes.NewValue(tftypes.String, gitPermissionsTestRepo)
	raw["principal"] = tftypes.NewValue(tftypes.String, gitPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model gitPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "repoV2/"+gitPermissionsTestProject+"/"+gitPermissionsTestRepo+"/"+gitPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["CreateTag"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["ForcePush"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["ForcePush"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["ForcePush"])
}
