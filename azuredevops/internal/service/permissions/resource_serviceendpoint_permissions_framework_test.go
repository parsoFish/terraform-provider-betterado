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

type serviceendpointPermissionsModel struct {
	ID                   types.String   `tfsdk:"id"`
	ProjectID            types.String   `tfsdk:"project_id"`
	ServiceEndpointID    types.String   `tfsdk:"serviceendpoint_id"`
	Principal            types.String   `tfsdk:"principal"`
	Permissions          types.Map      `tfsdk:"permissions"`
	Replace              types.Bool     `tfsdk:"replace"`
	InheritPermissions   types.Bool     `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map      `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map      `tfsdk:"inherited_permissions"`
	Timeouts             timeouts.Value `tfsdk:"timeouts"`
}

type serviceendpointPermissionsDataModel struct {
	ID                   types.String `tfsdk:"id"`
	ProjectID            types.String `tfsdk:"project_id"`
	ServiceEndpointID    types.String `tfsdk:"serviceendpoint_id"`
	Principal            types.String `tfsdk:"principal"`
	Permissions          types.Map    `tfsdk:"permissions"`
	InheritPermissions   types.Bool   `tfsdk:"inherit_permissions"`
	EffectivePermissions types.Map    `tfsdk:"effective_permissions"`
	InheritedPermissions types.Map    `tfsdk:"inherited_permissions"`
}

const (
	serviceendpointPermissionsTestProject    = "11111111-2222-3333-4444-555555555555"
	serviceendpointPermissionsTestEndpoint   = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	serviceendpointPermissionsTestGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	serviceendpointPermissionsTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	serviceendpointPermissionsBitUse         = 1
	serviceendpointPermissionsBitAdminister  = 2
	serviceendpointPermissionsBitCreate      = 4
)

func init() {
	// Keep the sync-loop unit tests fast.
	aclPermissionsPollInterval = time.Millisecond
}

// serviceendpointPermissionsFakes wires mocks for the namespace definition, the identity lookup and
// a scripted sequence of ACL answers.
type serviceendpointPermissionsFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

func newServiceEndpointPermissionsFakes(t *testing.T) *serviceendpointPermissionsFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("Use"), Bit: converter.Int(serviceendpointPermissionsBitUse)},
			{Name: converter.String("Administer"), Bit: converter.Int(serviceendpointPermissionsBitAdminister)},
			{Name: converter.String("Create"), Bit: converter.Int(serviceendpointPermissionsBitCreate)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(serviceendpointPermissionsTestDescriptor),
			SubjectDescriptor: converter.String(serviceendpointPermissionsTestGroup),
		}}, nil).AnyTimes()

	return &serviceendpointPermissionsFakes{
		security: sec,
		client: &client.AggregatedClient{
			Ctx:            context.Background(),
			SecurityClient: sec,
			IdentityClient: ident,
		},
	}
}

// serviceendpointPermissionsACL builds the ACL the service returns for the test principal.
func serviceendpointPermissionsACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			serviceendpointPermissionsTestDescriptor: {
				Descriptor:   converter.String(serviceendpointPermissionsTestDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

func serviceendpointPermissionsTestNamespace(t *testing.T, f *serviceendpointPermissionsFakes) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := newServiceEndpointPermissionsNamespace(f.client, serviceendpointPermissionsTestProject, serviceendpointPermissionsTestEndpoint)
	require.NoError(t, err)
	return sn
}

func TestServiceEndpointPermissions_waitSurvivesAStaleRead(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	gomock.InOrder(
		// the write is not visible yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(serviceendpointPermissionsACL(0, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse, serviceendpointPermissionsBitAdminister, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"Use":        securityhelper.PermissionTypeValues.Allow,
		"Administer": securityhelper.PermissionTypeValues.Deny,
	}

	details, err := aclPermissionsWait(context.Background(), serviceendpointPermissionsTestNamespace(t, f),
		serviceendpointPermissionsTestGroup, want, false, time.Second, time.Millisecond, serviceendpointPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["Use"])
}

func TestServiceEndpointPermissions_waitFailsWhenTheServiceNeverConverges(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(serviceendpointPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	want := map[securityhelper.ActionName]securityhelper.PermissionType{
		"Use": securityhelper.PermissionTypeValues.Allow,
	}

	_, err := aclPermissionsWait(context.Background(), serviceendpointPermissionsTestNamespace(t, f),
		serviceendpointPermissionsTestGroup, want, false, 30*time.Millisecond, time.Millisecond, serviceendpointPermissionsSpec().Wait)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "timed out")
	assert.Contains(t, err.Error(), "Use")
}

func TestServiceEndpointPermissions_waitHonoursACancelledContext(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(serviceendpointPermissionsACL(0, 0, nil, true), nil).AnyTimes()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := aclPermissionsWait(ctx, serviceendpointPermissionsTestNamespace(t, f), serviceendpointPermissionsTestGroup,
		map[securityhelper.ActionName]securityhelper.PermissionType{"Use": securityhelper.PermissionTypeValues.Allow},
		false, time.Minute, time.Millisecond, serviceendpointPermissionsSpec().Wait)

	require.ErrorIs(t, err, context.Canceled)
}

func TestServiceEndpointPermissions_waitForAReplaceSeesUnmanagedBitsDropped(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	gomock.InOrder(
		// the named permission is already set, the unmanaged Create has not been cleared yet
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse|serviceendpointPermissionsBitCreate, 0, nil, true), nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse, 0, nil, true), nil),
	)
	want := map[securityhelper.ActionName]securityhelper.PermissionType{"Use": securityhelper.PermissionTypeValues.Allow}

	details, err := aclPermissionsWait(context.Background(), serviceendpointPermissionsTestNamespace(t, f),
		serviceendpointPermissionsTestGroup, want, true, time.Second, time.Millisecond, serviceendpointPermissionsSpec().Wait)

	require.NoError(t, err)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Create"])
}

func TestServiceEndpointPermissions_aceDetailsExposeInheritanceAndExtendedInfo(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(serviceendpointPermissionsBitUse | serviceendpointPermissionsBitCreate),
		EffectiveDeny:  converter.Int(serviceendpointPermissionsBitAdminister),
		InheritedAllow: converter.Int(serviceendpointPermissionsBitCreate),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse, 0, ext, false), nil)

	details, err := serviceendpointPermissionsTestNamespace(t, f).GetPrincipalACEDetails(serviceendpointPermissionsTestGroup)

	require.NoError(t, err)
	require.True(t, details.ACLExists)
	require.NotNil(t, details.InheritPermissions)
	assert.False(t, *details.InheritPermissions)
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Explicit["Use"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Explicit["Create"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Effective["Create"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Deny, details.Effective["Administer"])
	assert.Equal(t, securityhelper.PermissionTypeValues.Allow, details.Inherited["Create"])
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, details.Inherited["Use"])
}

func TestServiceEndpointPermissions_aceDetailsWithoutAnACLOrACE(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	gomock.InOrder(
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{}, nil),
		f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
			Return(&[]security.AccessControlList{{InheritPermissions: converter.Bool(true)}}, nil),
	)
	sn := serviceendpointPermissionsTestNamespace(t, f)

	none, err := sn.GetPrincipalACEDetails(serviceendpointPermissionsTestGroup)
	require.NoError(t, err)
	assert.False(t, none.ACLExists)
	assert.Len(t, none.Explicit, 3)

	empty, err := sn.GetPrincipalACEDetails(serviceendpointPermissionsTestGroup)
	require.NoError(t, err)
	assert.True(t, empty.ACLExists)
	assert.Equal(t, securityhelper.PermissionTypeValues.NotSet, empty.Explicit["Use"])
	assert.Nil(t, empty.Effective, "no extended information was returned")
}

// serviceendpointPermissionsCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func serviceendpointPermissionsCaptureWrite(f *serviceendpointPermissionsFakes, posted *security.AccessControlEntry, merge *bool) {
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

func TestServiceEndpointPermissions_replaceDropsPermissionsTheConfigDoesNotName(t *testing.T) {
	for _, tc := range []struct {
		name          string
		replace       bool
		dropUnmanaged bool
		wantAllow     int
		wantMerge     bool
	}{
		// Create is set on the ACE and not named by the config.
		{"replace drops it", true, true, serviceendpointPermissionsBitUse, false},
		{"replace without drop keeps it", true, false, serviceendpointPermissionsBitUse | serviceendpointPermissionsBitCreate, false},
		{"merge keeps it", false, true, serviceendpointPermissionsBitUse | serviceendpointPermissionsBitCreate, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServiceEndpointPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
				Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitCreate, 0, nil, true), nil)
			var posted security.AccessControlEntry
			var merge bool
			serviceendpointPermissionsCaptureWrite(f, &posted, &merge)

			err := serviceendpointPermissionsTestNamespace(t, f).SetPrincipalPermissions(&[]securityhelper.SetPrincipalPermission{{
				Replace:       tc.replace,
				DropUnmanaged: tc.dropUnmanaged,
				PrincipalPermission: securityhelper.PrincipalPermission{
					SubjectDescriptor: serviceendpointPermissionsTestGroup,
					Permissions:       map[securityhelper.ActionName]securityhelper.PermissionType{"Use": securityhelper.PermissionTypeValues.Allow},
				},
			}})

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
		})
	}
}

func serviceendpointPermissionsTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	NewServiceEndpointPermissionsResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func serviceendpointPermissionsTestResource(t *testing.T, c *client.AggregatedClient) resource.Resource {
	t.Helper()
	r := NewServiceEndpointPermissionsResource()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return r
}

func TestServiceEndpointPermissions_importAdoptsEveryPermissionTheACESets(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(serviceendpointPermissionsBitUse),
		EffectiveDeny:  converter.Int(serviceendpointPermissionsBitAdminister),
		InheritedAllow: converter.Int(0),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse, serviceendpointPermissionsBitAdminister, ext, true), nil)
	r := serviceendpointPermissionsTestResource(t, f.client)
	sch := serviceendpointPermissionsTestSchema(t)
	token := buildServiceEndpointPermissionsToken(serviceendpointPermissionsTestProject, serviceendpointPermissionsTestEndpoint)

	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch.Schema,
		Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
	}}
	r.(resource.ResourceWithImportState).ImportState(context.Background(),
		resource.ImportStateRequest{ID: token + "/" + serviceendpointPermissionsTestGroup}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model serviceendpointPermissionsModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, serviceendpointPermissionsTestProject, model.ProjectID.ValueString())
	assert.Equal(t, serviceendpointPermissionsTestEndpoint, model.ServiceEndpointID.ValueString())
	assert.Equal(t, serviceendpointPermissionsTestGroup, model.Principal.ValueString())
	assert.True(t, model.Replace.ValueBool())

	perms := map[string]string{}
	require.False(t, model.Permissions.ElementsAs(context.Background(), &perms, false).HasError())
	assert.Equal(t, map[string]string{"Use": "allow", "Administer": "deny"}, perms, "not set permissions are not adopted")
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Len(t, model.EffectivePermissions.Elements(), 3)
	assert.Len(t, model.InheritedPermissions.Elements(), 3)
}

func TestServiceEndpointPermissions_importRejectsAMalformedID(t *testing.T) {
	r := serviceendpointPermissionsTestResource(t, newServiceEndpointPermissionsFakes(t).client)
	sch := serviceendpointPermissionsTestSchema(t)
	for _, id := range []string{"nogroup", "endpoints1/x/" + serviceendpointPermissionsTestGroup} {
		resp := resource.ImportStateResponse{State: tfsdk.State{
			Schema: sch.Schema,
			Raw:    tftypes.NewValue(sch.Schema.Type().TerraformType(context.Background()), nil),
		}}
		r.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
		assert.True(t, resp.Diagnostics.HasError(), "id %q", id)
	}
}

func TestServiceEndpointPermissions_readKeepsTheCaseOfAConfiguredValue(t *testing.T) {
	details := &securityhelper.PrincipalACEDetails{
		ACLExists: true,
		Explicit: map[securityhelper.ActionName]securityhelper.PermissionType{
			"Use": "allow", "Administer": "deny", "Create": "notset",
		},
	}
	got := aclPermissionsManaged(details,
		map[string]string{"Use": "Allow", "Administer": "allow", "Gone": "deny"})

	assert.Equal(t, map[string]string{
		"Use":        "Allow", // same value, configured case kept
		"Administer": "deny",  // the service differs: drift is shown
	}, got)
}

func TestServiceEndpointPermissions_permissionValuesAreCaseInsensitiveAndChecked(t *testing.T) {
	sch := serviceendpointPermissionsTestSchema(t).Schema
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

func TestServiceEndpointPermissionsDataSource_readsExplicitInheritedAndEffective(t *testing.T) {
	f := newServiceEndpointPermissionsFakes(t)
	ext := &security.AceExtendedInformation{
		EffectiveAllow: converter.Int(serviceendpointPermissionsBitUse | serviceendpointPermissionsBitCreate),
		EffectiveDeny:  converter.Int(0),
		InheritedAllow: converter.Int(serviceendpointPermissionsBitCreate),
		InheritedDeny:  converter.Int(0),
	}
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitUse, 0, ext, true), nil)

	ds := NewServiceEndpointPermissionsDataSource()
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
	raw["project_id"] = tftypes.NewValue(tftypes.String, serviceendpointPermissionsTestProject)
	raw["serviceendpoint_id"] = tftypes.NewValue(tftypes.String, serviceendpointPermissionsTestEndpoint)
	raw["principal"] = tftypes.NewValue(tftypes.String, serviceendpointPermissionsTestGroup)
	objType := sch.Type().TerraformType(context.Background())

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{
		Config: tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, raw)},
	}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model serviceendpointPermissionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "endpoints/"+serviceendpointPermissionsTestProject+"/"+serviceendpointPermissionsTestEndpoint+"/"+serviceendpointPermissionsTestGroup, model.ID.ValueString())
	assert.True(t, model.InheritPermissions.ValueBool())
	assert.Equal(t, types.StringValue("allow"), model.Permissions.Elements()["Use"])
	assert.Equal(t, types.StringValue("notset"), model.Permissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("allow"), model.EffectivePermissions.Elements()["Create"])
	assert.Equal(t, types.StringValue("allow"), model.InheritedPermissions.Elements()["Create"])
}

func TestServiceEndpointPermissions_applyDropsUnmanagedBitsOnReplaceAndWaitsForTheWrite(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		wantAllow int
		wantMerge bool
	}{
		{"replace clears what the config does not name", true, serviceendpointPermissionsBitUse, false},
		{"merge keeps it", false, serviceendpointPermissionsBitUse | serviceendpointPermissionsBitCreate, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newServiceEndpointPermissionsFakes(t)
			var posted security.AccessControlEntry
			var merge bool
			serviceendpointPermissionsCaptureWrite(f, &posted, &merge)
			wantAfter := serviceendpointPermissionsBitUse
			if !tc.replace {
				wantAfter |= serviceendpointPermissionsBitCreate
			}
			gomock.InOrder(
				// SetPrincipalPermissions reads the ACL, Create is set on it and not named by the config
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitCreate, 0, nil, true), nil),
				// the first poll still shows the old ACE (stale read)
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(serviceendpointPermissionsACL(serviceendpointPermissionsBitCreate, 0, nil, true), nil),
				f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
					Return(serviceendpointPermissionsACL(wantAfter, 0, nil, true), nil),
			)
			r := &aclPermissionsResource{spec: serviceendpointPermissionsSpec(), client: f.client}
			model := serviceendpointPermissionsModel{
				ProjectID:   types.StringValue(serviceendpointPermissionsTestProject),
				Principal:   types.StringValue(serviceendpointPermissionsTestGroup),
				Replace:     types.BoolValue(tc.replace),
				Permissions: types.MapValueMust(types.StringType, map[string]attr.Value{"Use": types.StringValue("Allow")}),
			}

			err := aclPermissionsTestApply(t, r, &model, time.Second)

			require.NoError(t, err)
			assert.Equal(t, tc.wantAllow, *posted.Allow)
			assert.Equal(t, tc.wantMerge, merge)
			assert.Equal(t, "endpoints/"+serviceendpointPermissionsTestProject+"/"+serviceendpointPermissionsTestGroup, model.ID.ValueString())
			assert.True(t, model.InheritPermissions.ValueBool())
		})
	}
}
