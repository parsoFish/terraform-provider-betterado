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

type servicehookPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type servicehookPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	servicehookPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	servicehookPermissionsTestGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	servicehookPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	servicehookPermissionsBitView        = 1
	servicehookPermissionsBitEdit        = 2
	servicehookPermissionsBitPublish     = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

// servicehookPermissionsFakes wires mocks for the namespace definition, the identity
// lookup and a scripted sequence of ACL answers.
type servicehookPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

func newServicehookPermissionsFakes(t *testing.T) *servicehookPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("ViewSubscriptions"), Bit: converter.Int(servicehookPermissionsBitView)},
			{Name: converter.String("EditSubscriptions"), Bit: converter.Int(servicehookPermissionsBitEdit)},
			{Name: converter.String("PublishEvents"), Bit: converter.Int(servicehookPermissionsBitPublish)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(servicehookPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(servicehookPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &servicehookPermissionsFakes{
		security: sec,
		client: &client.AggregatedClient{
			Ctx:            context.Background(),
			SecurityClient: sec,
			IdentityClient: ident,
		},
	}
}

// servicehookPermissionsACL builds the ACL the service returns for the test principal.
func servicehookPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			servicehookPermissionsTestDescriptor: {
				Descriptor:   converter.String(servicehookPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func servicehookPermissionsTestNamespace(t *testing.T, f *servicehookPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newServicehookPermissionsNamespace(f.client, servicehookPermissionsTestProject)
	require.NoError(t, err)
	return sn
}

func servicehookPermissionsViewAllowed() map[securityhelper.ActionName]securityhelper.PermissionType {
	return map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewSubscriptions": securityhelper.PermissionTypeValues.Allow,
	}
}

func TestServicehookPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(servicehookPermissionsBitView, servicehookPermissionsBitEdit, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"ViewSubscriptions": securityhelper.PermissionTypeValues.Allow,
		"EditSubscriptions": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), servicehookPermissionsTestNamespace(t, f),
		servicehookPermissionsTestGroup, want, false, time.Second, time.Millisecond, servicehookPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["ViewSubscriptions"])
}

// The sync loop used to fall through silently when its deadline passed and report
// success without the permissions having converged.
func TestServicehookPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(servicehookPermissionsACL(0, 0, nil, true), nil).AnyTimes()

	_, err := aclPermissionsWait(context.Background(), servicehookPermissionsTestNamespace(t, f),
		servicehookPermissionsTestGroup, servicehookPermissionsViewAllowed(), false, 30*time.Millisecond, time.Millisecond, servicehookPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "ViewSubscriptions")
}

func TestServicehookPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(servicehookPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, servicehookPermissionsTestNamespace(t, f), servicehookPermissionsTestGroup,
		servicehookPermissionsViewAllowed(), false, time.Minute, time.Millisecond, servicehookPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestServicehookPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged PublishEvents has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(servicehookPermissionsBitView|servicehookPermissionsBitPublish, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(servicehookPermissionsBitView, 0, nil, true), nil),
	)

	details, err := aclPermissionsWait(context.Background(), servicehookPermissionsTestNamespace(t, f),
		servicehookPermissionsTestGroup, servicehookPermissionsViewAllowed(), true, time.Second, time.Millisecond, servicehookPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["PublishEvents"])
}

func TestServicehookPermissions_aceDetailsExposeInheritanceAndExtendedInfo(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(servicehookPermissionsBitView | servicehookPermissionsBitPublish),
		EffectiveDeny:  converter.Int(servicehookPermissionsBitEdit),
		InheritedAllow: converter.Int(servicehookPermissionsBitPublish),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(servicehookPermissionsACL(servicehookPermissionsBitView, 0, ext, false), nil)

	details, err := servicehookPermissionsTestNamespace(t, f).GetPrincipalACEDetails(servicehookPermissionsTestGroup)

	require.NoError(t, err)
	require.True(t, details.ACLExists)
	require.NotNil(t, details.InheritPermissions)
	assert.False(t, *details.InheritPermissions)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["ViewSubscriptions"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["PublishEvents"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Effective["PublishEvents"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Deny, details.Effective["EditSubscriptions"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Inherited["PublishEvents"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Inherited["ViewSubscriptions"])
}

func TestServicehookPermissions_aceDetailsWithoutAnACLOrACE(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	gomock.InOrder(
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{{InheritPermissions: converter.Bool(true)}}, nil),
	)
	sn := servicehookPermissionsTestNamespace(t, f)

	none, err := sn.GetPrincipalACEDetails(servicehookPermissionsTestGroup)
	require.NoError(t, err)
	assert.False(t, none.ACLExists)
	assert.Len(t, none.Explicit, 3)

	empty, err := sn.GetPrincipalACEDetails(servicehookPermissionsTestGroup)
	require.NoError(t, err)
	assert.True(t, empty.ACLExists)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, empty.Explicit["ViewSubscriptions"])
	assert.Nil(t, empty.Effective, "no extended information was returned")
}

// servicehookPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func servicehookPermissionsCaptureWrite(f *servicehookPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

// replace = true used to keep the bits the configuration does not name, because the
// written ACE was seeded from the one the principal already holds.
func TestServicehookPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// PublishEvents is set on the ACE and not named by the config.
		{"replace drops it", true, true, servicehookPermissionsBitView, false},
		{"replace without drop keeps it", true, false, servicehookPermissionsBitView | servicehookPermissionsBitPublish, false},
		{"merge keeps it", false, true, servicehookPermissionsBitView | servicehookPermissionsBitPublish, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServicehookPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(servicehookPermissionsACL(servicehookPermissionsBitPublish, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			servicehookPermissionsCaptureWrite(f, &posted, &merge)

			err := servicehookPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: servicehookPermissionsTestGroup,
					Permissions:       servicehookPermissionsViewAllowed(),
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}

func servicehookPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewServiceHookPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func servicehookPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewServiceHookPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func servicehookPermissionsImport(t *testing.T, r resource.Resource, id string) resource.ImportStateResponse {
	t.Helper()
	sch := servicehookPermissionsTestSchema(t)
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestServicehookPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(servicehookPermissionsBitView),
		EffectiveDeny:  converter.Int(servicehookPermissionsBitEdit),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(servicehookPermissionsACL(servicehookPermissionsBitView, servicehookPermissionsBitEdit, ext, true), nil)
	r := servicehookPermissionsTestResource(t, f.client)

	resp := servicehookPermissionsImport(t, r, servicehookPermissionsToken(servicehookPermissionsTestProject)+"/"+servicehookPermissionsTestGroup)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model servicehookPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "PublisherSecurity/"+servicehookPermissionsTestProject+"/"+servicehookPermissionsTestGroup, model.ID.ValueString())
	assert.Equal(t, servicehookPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, servicehookPermissionsTestGroup, model.Principal.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"ViewSubscriptions": "allow", "EditSubscriptions": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestServicehookPermissions_importOfTheOrganisationToken(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			assert.Equal(t, "PublisherSecurity", *args.Token)
			return servicehookPermissionsACL(servicehookPermissionsBitPublish, 0, nil, true), nil
		})
	r := servicehookPermissionsTestResource(t, f.client)

	resp := servicehookPermissionsImport(t, r, "PublisherSecurity/"+servicehookPermissionsTestGroup)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model servicehookPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.True(t, model.ProjectID.IsNull())
	assert.Equal(t, "PublisherSecurity/"+servicehookPermissionsTestGroup, model.ID.ValueString())
}

func TestServicehookPermissions_importFailsWhenTheTokenHasNoACL(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil)

	resp := servicehookPermissionsImport(t, servicehookPermissionsTestResource(t, f.client),
		"PublisherSecurity/"+servicehookPermissionsTestProject+"/"+servicehookPermissionsTestGroup)

	assert.True(t, resp.Diagnostics.HasError())
}

func TestServicehookPermissions_importRejectsAMalformedID(t *testing.T) {
	r := servicehookPermissionsTestResource(t, newServicehookPermissionsFakes(t).client)
	for _, id := range []string{
		"nogroup",
		"/" + servicehookPermissionsTestGroup,
		"PublisherSecurity/",
		"PublisherSecurity/not-a-uuid/" + servicehookPermissionsTestGroup,
		"OtherSecurity/" + servicehookPermissionsTestProject + "/" + servicehookPermissionsTestGroup,
	} {
		resp := servicehookPermissionsImport(t, r, id)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestServicehookPermissions_parseIDSplitsAtTheLastSlash(t *testing.T) {
	project, principal, err := servicehookPermissionsParseID("PublisherSecurity/" + servicehookPermissionsTestProject + "/" + servicehookPermissionsTestGroup)
	require.NoError(t, err)
	assert.Equal(t, servicehookPermissionsTestProject, project)
	assert.Equal(t, servicehookPermissionsTestGroup, principal)

	project, principal, err = servicehookPermissionsParseID("PublisherSecurity/" + servicehookPermissionsTestGroup)
	require.NoError(t, err)
	assert.Empty(t, project)
	assert.Equal(t, servicehookPermissionsTestGroup, principal)
}

// "Allow" in configuration and "allow" from the service are the same permission.
func TestServicehookPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"ViewSubscriptions": "allow", "EditSubscriptions": "deny", "PublishEvents": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"ViewSubscriptions": "Allow", "EditSubscriptions": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"ViewSubscriptions": "Allow", // same value, configured case kept
		"EditSubscriptions": "deny",  // the service differs: drift is shown
	}, got)
}

func TestServicehookPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := servicehookPermissionsTestSchema(t).Schema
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

// servicehookPermissionsPlan builds a resource plan or state value.
func servicehookPermissionsObject(t *testing.T, sch resource.SchemaResponse, perms map[string]string) tftypes.Value {
	t.Helper()
	objType := sch.Schema.Type().TerraformType(context.Background())
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Schema.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	permVals := map[string]tftypes.Value{}
	for k, v := range perms {
		permVals[k] = tftypes.NewValue(tftypes.String, v)
	}
	raw["project_id"] = tftypes.NewValue(tftypes.String, servicehookPermissionsTestProject)
	raw["principal"] = tftypes.NewValue(tftypes.String, servicehookPermissionsTestGroup)
	raw["permissions"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, permVals)
	raw["replace"] = tftypes.NewValue(tftypes.Bool, true)
	return tftypes.NewValue(objType, raw)
}

// Create must not trust a read issued straight after the write: it waits for the ACE
// to show what was written, then reports the computed attributes of that read.
func TestServicehookPermissions_createWaitsForAStaleReadAndFillsComputedAttributes(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(servicehookPermissionsBitView),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	// the ACL the write finds, then a stale read, then the converged one
	gomock.InOrder(
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlEntry{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(servicehookPermissionsACL(servicehookPermissionsBitView, 0, ext, true), nil),
	)
	r := servicehookPermissionsTestResource(t, f.client)
	sch := servicehookPermissionsTestSchema(t)
	plan := servicehookPermissionsObject(t, sch, map[string]string{"ViewSubscriptions": "Allow"})

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch.Schema, Raw: plan}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model servicehookPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "PublisherSecurity/"+servicehookPermissionsTestProject+"/"+servicehookPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["ViewSubscriptions"])
	assert.Equal(t, types.StringValue("Allow"), model.Permissions.Elements()["ViewSubscriptions"], "configured case is kept")
}

func TestServicehookPermissions_readRemovesAnACLThatIsGone(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{}, nil)
	r := servicehookPermissionsTestResource(t, f.client)
	sch := servicehookPermissionsTestSchema(t)
	state := servicehookPermissionsObject(t, sch, map[string]string{"ViewSubscriptions": "allow"})

	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: state}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: sch.Schema, Raw: state}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "the resource is removed from state")
}

func TestServicehookPermissions_readReportsOtherErrors(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(nil, assert.AnError)
	r := servicehookPermissionsTestResource(t, f.client)
	sch := servicehookPermissionsTestSchema(t)
	state := servicehookPermissionsObject(t, sch, map[string]string{"ViewSubscriptions": "allow"})

	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: state}}
	r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: sch.Schema, Raw: state}}, &resp)

	assert.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "an error is not a deletion")
}

func TestServicehookPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(servicehookPermissionsBitView | servicehookPermissionsBitPublish),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(servicehookPermissionsBitPublish),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(servicehookPermissionsACL(servicehookPermissionsBitView, 0, ext, true), nil)

	ds := NewServiceHookPermissionsDataSource()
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
	raw["project_id"] = tftypes.NewValue(tftypes.String, servicehookPermissionsTestProject)
	raw["principal"] = tftypes.NewValue(tftypes.String, servicehookPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model servicehookPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "PublisherSecurity/"+servicehookPermissionsTestProject+"/"+servicehookPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["ViewSubscriptions"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["PublishEvents"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["PublishEvents"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["PublishEvents"])
}

func TestServicehookPermissionsDataSource_withoutAProjectReadsTheOrganisationToken(t *testing.T) {
	f := newServicehookPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.QueryAccessControlListsArgs) (*[]security.AccessControlList, error) {
			assert.Equal(t, "PublisherSecurity", *args.Token)
			return &[]security.AccessControlList{}, nil
		})

	ds := NewServiceHookPermissionsDataSource()
	ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: f.client}, &datasource.ConfigureResponse{})
	var schResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schResp)
	sch := schResp.Schema
	raw := map[string]tftypes.Value{}
	for name, a := range sch.Attributes {
		raw[name] = tftypes.NewValue(a.GetType().TerraformType(context.Background()), nil)
	}
	raw["principal"] = tftypes.NewValue(tftypes.String, servicehookPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model servicehookPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "PublisherSecurity/"+servicehookPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.IsNull(), "a token without an ACL says nothing about inheritance")
	assert.True(t, model.EffectivePermissions.IsNull())
}
