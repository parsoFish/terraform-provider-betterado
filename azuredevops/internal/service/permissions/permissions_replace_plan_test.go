//go:build all || permissions

package permissions

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	sdkschema "github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	permissionsReplaceTestDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-9"
	permissionsReplaceTestPrincipal  = "vssgp.Uy0xLTktOTk5"
	permissionsReplaceTestProject    = "11111111-2222-3333-4444-555555555555"
	permissionsReplaceTestUUID       = "aaaaaaaa-0000-0000-0000-000000000001"
	permissionsReplaceBitRead        = 1
	permissionsReplaceBitWrite       = 2
	permissionsReplaceBitDelete      = 4
)

type permissionsReplaceFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

// newPermissionsReplaceFakes wires mocks for the namespace definition, the identity lookup
// and the objects the tokens of the resources are derived from. The ACL the service returns
// for the principal is scripted with holds.
func newPermissionsReplaceFakes(t *testing.T) *permissionsReplaceFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	wit := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	witProcess := azdosdkmocks.NewMockWorkitemtrackingprocessClient(ctrl)
	bld := azdosdkmocks.NewMockBuildClient(ctrl)

	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("GENERIC_READ"), Bit: converter.Int(permissionsReplaceBitRead)},
			{Name: converter.String("GENERIC_WRITE"), Bit: converter.Int(permissionsReplaceBitWrite)},
			{Name: converter.String("DELETE"), Bit: converter.Int(permissionsReplaceBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(permissionsReplaceTestDescriptor),
			SubjectDescriptor: converter.String(permissionsReplaceTestPrincipal),
		}}, nil).AnyTimes()

	// the lookups behind the tokens of the area, iteration, build, process and query resources
	root := uuid.MustParse(permissionsReplaceTestUUID)
	wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
		Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root}, nil).AnyTimes()
	witProcess.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).
		Return(&workitemtrackingprocess.ProcessInfo{TypeId: &root}, nil).AnyTimes()
	bld.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
		Return(&build.BuildDefinition{Path: converter.String(`\`)}, nil).AnyTimes()
	bld.EXPECT().GetFolders(gomock.Any(), gomock.Any()).
		Return(&[]build.Folder{{Path: converter.String(`\Team`)}}, nil).AnyTimes()

	return &permissionsReplaceFakes{
		security: sec,
		client: &client.AggregatedClient{
			Ctx:                           context.Background(),
			SecurityClient:                sec,
			IdentityClient:                ident,
			WorkItemTrackingClient:        wit,
			WorkItemTrackingProcessClient: witProcess,
			BuildClient:                   bld,
		},
	}
}

// holds scripts the ACL of the test principal.
func (f *permissionsReplaceFakes) holds(allow, deny int) {
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(&[]security.AccessControlList{{AcesDictionary: &map[string]security.AccessControlEntry{
			permissionsReplaceTestDescriptor: {
				Descriptor: converter.String(permissionsReplaceTestDescriptor),
				Allow:      &allow,
				Deny:       &deny,
			},
		}}}, nil).AnyTimes()
}

func (f *permissionsReplaceFakes) namespace() permissionsNamespaceFunc {
	return func() (*securityhelper.SecurityNamespace, error) {
		return securityhelper.NewSecurityNamespace(nil, f.client, securityhelper.SecurityNamespaceIDValues.Library,
			func(_ *sdkschema.ResourceData, _ *client.AggregatedClient) (string, error) {
				return "Library/test", nil
			})
	}
}

func permissionsReplaceTestTarget(replace bool, perms map[string]string) permissionsReplaceTarget {
	elems := make(map[string]attr.Value, len(perms))
	for action, value := range perms {
		elems[action] = types.StringValue(value)
	}
	return permissionsReplaceTarget{
		Principal:   types.StringValue(permissionsReplaceTestPrincipal),
		Permissions: types.MapValueMust(types.StringType, elems),
		Replace:     types.BoolValue(replace),
	}
}

func permissionsReplaceNeverNamespace(t *testing.T) permissionsNamespaceFunc {
	return func() (*securityhelper.SecurityNamespace, error) {
		t.Helper()
		t.Fatal("the principal's entry must not be read")
		return nil, nil
	}
}

func warningsOf(t *testing.T, diags diag.Diagnostics) []diag.Diagnostic {
	t.Helper()
	require.False(t, diags.HasError(), "the check must never fail the plan: %v", diags)
	return diags.Warnings()
}

func TestPermissionsReplaceWarnings_namesTheActionsThatWillBeCleared(t *testing.T) {
	f := newPermissionsReplaceFakes(t)
	// READ is named; WRITE (allow) and DELETE (deny) are not
	f.holds(permissionsReplaceBitRead|permissionsReplaceBitWrite, permissionsReplaceBitDelete)

	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}), f.namespace())

	warnings := warningsOf(t, diags)
	require.Len(t, warnings, 1)
	detail := warnings[0].Detail()
	assert.Contains(t, warnings[0].Summary(), "betterado_widget_permissions")
	assert.Contains(t, detail, permissionsReplaceTestPrincipal)
	assert.Contains(t, detail, "DELETE, GENERIC_WRITE", "the actions are named, sorted")
	assert.NotContains(t, detail, "GENERIC_READ", "a named action is not cleared")
	assert.Contains(t, detail, "replace = false")
}

func TestPermissionsReplaceWarnings_namesTheBitsThatHaveNoActionName(t *testing.T) {
	// the namespace names bits 1, 2 and 4; the entry also holds allow 0x8 and deny 0x10
	f := newPermissionsReplaceFakes(t)
	f.holds(permissionsReplaceBitRead|permissionsReplaceBitWrite|0x8, 0x10)

	warnings := warningsOf(t, permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}), f.namespace()))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "GENERIC_WRITE, plus 2 further bits the namespace gives no action name (1 allow bit 0x8, 1 deny bit 0x10)")
}

func TestPermissionsReplaceWarnings_anEntryHoldingOnlyBitsWithoutAnActionNameStillWarns(t *testing.T) {
	f := newPermissionsReplaceFakes(t)
	f.holds(permissionsReplaceBitRead, 0x10)

	warnings := warningsOf(t, permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}), f.namespace()))

	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Detail(), "1 bit the namespace gives no action name (1 deny bit 0x10)")
	assert.NotContains(t, warnings[0].Detail(), "further")
}

func TestPermissionsReplaceWarnings_silentWhenNothingWouldBeCleared(t *testing.T) {
	for name, perms := range map[string]map[string]string{
		"every held action is named":           {"GENERIC_READ": "allow", "GENERIC_WRITE": "deny"},
		"an unheld action is named as notset":  {"GENERIC_READ": "allow", "GENERIC_WRITE": "deny", "DELETE": "notset"},
		"a held action is named as notset too": {"GENERIC_READ": "notset", "GENERIC_WRITE": "deny"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			f.holds(permissionsReplaceBitRead, permissionsReplaceBitWrite)

			diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
				permissionsReplaceTestTarget(true, perms), f.namespace())

			assert.Empty(t, diags)
		})
	}
}

func TestPermissionsReplaceWarnings_silentWithoutAnEntryForThePrincipal(t *testing.T) {
	f := newPermissionsReplaceFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)

	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}), f.namespace())

	assert.Empty(t, diags)
}

func TestPermissionsReplaceWarnings_silentWhenReplaceIsFalse(t *testing.T) {
	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(false, map[string]string{"GENERIC_READ": "allow"}), permissionsReplaceNeverNamespace(t))

	assert.Empty(t, diags)
}

func TestPermissionsReplaceWarnings_silentWhileAnythingIsUnknown(t *testing.T) {
	known := permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"})
	unknownPrincipal := known
	unknownPrincipal.Principal = types.StringUnknown()
	nullPrincipal := known
	nullPrincipal.Principal = types.StringNull()
	unknownPermissions := known
	unknownPermissions.Permissions = types.MapUnknown(types.StringType)
	unknownReplace := known
	unknownReplace.Replace = types.BoolUnknown()
	unknownScope := known
	unknownScope.Scope = []attr.Value{types.StringValue(permissionsReplaceTestProject), types.StringUnknown()}

	for name, target := range map[string]permissionsReplaceTarget{
		"principal":    unknownPrincipal,
		"no principal": nullPrincipal,
		"permissions":  unknownPermissions,
		"replace":      unknownReplace,
		"scope":        unknownScope,
	} {
		t.Run(name, func(t *testing.T) {
			diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions", target, permissionsReplaceNeverNamespace(t))

			assert.Empty(t, diags)
		})
	}
}

func TestPermissionsReplaceWarnings_aNullScopeAttributeIsKnown(t *testing.T) {
	f := newPermissionsReplaceFakes(t)
	f.holds(permissionsReplaceBitWrite, 0)
	target := permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"})
	target.Scope = []attr.Value{types.StringValue(permissionsReplaceTestProject), types.StringNull()}

	warnings := warningsOf(t, permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions", target, f.namespace()))

	require.Len(t, warnings, 1)
}

func TestPermissionsReplaceWarnings_aFailedReadIsAWarningNotAnError(t *testing.T) {
	f := newPermissionsReplaceFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}), f.namespace())

	warnings := warningsOf(t, diags)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "Could not check")
	assert.Contains(t, warnings[0].Summary(), "betterado_widget_permissions")
	assert.Contains(t, warnings[0].Detail(), "service unavailable")
}

func TestPermissionsReplaceWarnings_aTokenThatCannotBeBuiltIsAWarningNotAnError(t *testing.T) {
	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}),
		func() (*securityhelper.SecurityNamespace, error) { return nil, errors.New("lookup failed") })

	warnings := warningsOf(t, diags)
	require.Len(t, warnings, 1)
	assert.Contains(t, warnings[0].Summary(), "Could not check")
	assert.Contains(t, warnings[0].Detail(), "lookup failed")
}

func TestPermissionsReplaceWarnings_aTargetThatDoesNotExistYetHasNothingToClear(t *testing.T) {
	diags := permissionsReplaceWarnings(context.Background(), "betterado_widget_permissions",
		permissionsReplaceTestTarget(true, map[string]string{"GENERIC_READ": "allow"}),
		func() (*securityhelper.SecurityNamespace, error) { return nil, nil })

	assert.Empty(t, diags)
}

// permissionsReplaceResources lists the twenty resources that carry the replace attribute, with the
// attributes that select the token of each one.
func permissionsReplaceResources() []struct {
	name  string
	build func() resource.Resource
	scope map[string]attr.Value
} {
	project := types.StringValue(permissionsReplaceTestProject)
	return []struct {
		name  string
		build func() resource.Resource
		scope map[string]attr.Value
	}{
		{"area", NewAreaPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"iteration", NewIterationPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"build_definition", NewBuildDefinitionPermissionsResource, map[string]attr.Value{"project_id": project, "build_definition_id": types.StringValue("12")}},
		{"build_folder", NewBuildFolderPermissionsResource, map[string]attr.Value{"project_id": project, "path": types.StringValue(`\Team`)}},
		{"git", NewGitPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"library", NewLibraryPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"project", NewProjectPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"release_definition", NewReleaseDefinitionPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"serviceendpoint", NewServiceEndpointPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"servicehook", NewServiceHookPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"tagging", NewTaggingPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"variable_group", NewVariableGroupPermissionsResource, map[string]attr.Value{"project_id": project, "variable_group_id": types.StringValue("3")}},
		{"workitemquery", NewWorkItemQueryPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"workitemtrackingprocess_process", NewWorkItemTrackingProcessPermissionsResource, map[string]attr.Value{"process_id": types.StringValue(permissionsReplaceTestUUID)}},
		{"secure_file", NewSecureFilePermissionsResource, map[string]attr.Value{"project_id": project, "secure_file_id": types.StringValue(permissionsReplaceTestUUID)}},
		{"task_group", NewTaskGroupPermissionsResource, map[string]attr.Value{"project_id": project, "task_group_id": types.StringValue(permissionsReplaceTestUUID)}},
		{"tfvc", NewTfvcPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"release_folder", NewReleaseFolderPermissionsResource, map[string]attr.Value{"project_id": project, "path": types.StringValue(`\Team`)}},
		{"environment", NewEnvironmentPermissionsResource, map[string]attr.Value{"project_id": project}},
		{"agent_pool", NewAgentPoolPermissionsResource, map[string]attr.Value{"project_id": project}},
	}
}

func permissionsReplaceSchemaOf(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func permissionsReplaceTypeName(r resource.Resource) string {
	var resp resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	return resp.TypeName
}

// permissionsReplacePlanOf builds a plan of the resource with every attribute null but the ones given.
func permissionsReplacePlanOf(t *testing.T, sch schema.Schema, values map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	objType, ok := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		attrs[name] = tftypes.NewValue(typ, nil)
	}
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(objType, attrs)}
	for name, value := range values {
		require.False(t, plan.SetAttribute(context.Background(), path.Root(name), value).HasError(), name)
	}
	return plan
}

func permissionsReplaceNullState(sch schema.Schema) tfsdk.State {
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
}

func permissionsReplaceModifyPlan(t *testing.T, r resource.Resource, plan tfsdk.Plan, state tfsdk.State) diag.Diagnostics {
	t.Helper()
	modifier, ok := r.(resource.ResourceWithModifyPlan)
	require.True(t, ok, "%T must implement ModifyPlan", r)
	resp := resource.ModifyPlanResponse{Plan: plan}
	modifier.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan, State: state}, &resp)
	return resp.Diagnostics
}

func permissionsReplaceConfigure(t *testing.T, r resource.Resource, c *client.AggregatedClient) {
	t.Helper()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: c}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

// Every resource with a replace attribute warns, at plan time, of the permissions a create or an
// update will clear; and stays silent when nothing is cleared, on a destroy and when nothing changes.
func TestPermissionsReplacePlan_everyResourceWarnsOfWhatItWillClear(t *testing.T) {
	require.Len(t, permissionsReplaceResources(), 20)
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			// READ is named by the configuration; WRITE (allow) and DELETE (deny) are not
			f.holds(permissionsReplaceBitRead|permissionsReplaceBitWrite, permissionsReplaceBitDelete)
			r := tc.build()
			permissionsReplaceConfigure(t, r, f.client)
			sch := permissionsReplaceSchemaOf(t, r)
			typeName := permissionsReplaceTypeName(r)

			planValues := func(replace bool, perms map[string]string) map[string]attr.Value {
				elems := map[string]attr.Value{}
				for action, value := range perms {
					elems[action] = types.StringValue(value)
				}
				values := map[string]attr.Value{
					"principal":   types.StringValue(permissionsReplaceTestPrincipal),
					"permissions": types.MapValueMust(types.StringType, elems),
					"replace":     types.BoolValue(replace),
				}
				for name, value := range tc.scope {
					values[name] = value
				}
				return values
			}
			named := map[string]string{"GENERIC_READ": "allow"}

			// create
			plan := permissionsReplacePlanOf(t, sch, planValues(true, named))
			warnings := warningsOf(t, permissionsReplaceModifyPlan(t, r, plan, permissionsReplaceNullState(sch)))
			require.Len(t, warnings, 1)
			assert.Contains(t, warnings[0].Summary(), typeName)
			assert.Contains(t, warnings[0].Detail(), "DELETE, GENERIC_WRITE")
			assert.Contains(t, warnings[0].Detail(), permissionsReplaceTestPrincipal)

			// update: the state differs from the plan
			earlier := permissionsReplacePlanOf(t, sch, planValues(true, map[string]string{"GENERIC_READ": "deny"}))
			state := tfsdk.State{Schema: sch, Raw: earlier.Raw}
			assert.Len(t, warningsOf(t, permissionsReplaceModifyPlan(t, r, plan, state)), 1)

			// nothing changes: no warning, however much the entry holds
			unchanged := tfsdk.State{Schema: sch, Raw: plan.Raw}
			assert.Empty(t, permissionsReplaceModifyPlan(t, r, plan, unchanged))

			// destroy
			destroyed := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
			assert.Empty(t, permissionsReplaceModifyPlan(t, r, destroyed, state))

			// replace = false keeps what the configuration does not name
			merged := permissionsReplacePlanOf(t, sch, planValues(false, named))
			assert.Empty(t, permissionsReplaceModifyPlan(t, r, merged, permissionsReplaceNullState(sch)))
		})
	}
}

func TestPermissionsReplacePlan_silentWhenTheEntryHoldsOnlyWhatIsNamed(t *testing.T) {
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			f.holds(permissionsReplaceBitRead, 0)
			r := tc.build()
			permissionsReplaceConfigure(t, r, f.client)
			sch := permissionsReplaceSchemaOf(t, r)
			values := map[string]attr.Value{
				"principal":   types.StringValue(permissionsReplaceTestPrincipal),
				"permissions": types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
				"replace":     types.BoolValue(true),
			}
			for name, value := range tc.scope {
				values[name] = value
			}

			diags := permissionsReplaceModifyPlan(t, r, permissionsReplacePlanOf(t, sch, values), permissionsReplaceNullState(sch))

			assert.Empty(t, diags)
		})
	}
}

func TestPermissionsReplacePlan_silentWhileThePrincipalIsUnknown(t *testing.T) {
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			// no ACL is scripted: a read would fail the test
			f := newPermissionsReplaceFakes(t)
			r := tc.build()
			permissionsReplaceConfigure(t, r, f.client)
			sch := permissionsReplaceSchemaOf(t, r)
			values := map[string]attr.Value{
				"principal":   types.StringUnknown(),
				"permissions": types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
				"replace":     types.BoolValue(true),
			}
			for name, value := range tc.scope {
				values[name] = value
			}

			diags := permissionsReplaceModifyPlan(t, r, permissionsReplacePlanOf(t, sch, values), permissionsReplaceNullState(sch))

			assert.Empty(t, diags)
		})
	}
}

func TestPermissionsReplacePlan_aFailedReadWarnsAndDoesNotFailThePlan(t *testing.T) {
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			f := newPermissionsReplaceFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable")).AnyTimes()
			r := tc.build()
			permissionsReplaceConfigure(t, r, f.client)
			sch := permissionsReplaceSchemaOf(t, r)
			values := map[string]attr.Value{
				"principal":   types.StringValue(permissionsReplaceTestPrincipal),
				"permissions": types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
				"replace":     types.BoolValue(true),
			}
			for name, value := range tc.scope {
				values[name] = value
			}

			warnings := warningsOf(t, permissionsReplaceModifyPlan(t, r, permissionsReplacePlanOf(t, sch, values), permissionsReplaceNullState(sch)))

			require.Len(t, warnings, 1)
			assert.Contains(t, warnings[0].Summary(), "Could not check")
			assert.Contains(t, warnings[0].Summary(), permissionsReplaceTypeName(r))
		})
	}
}

func TestPermissionsReplacePlan_aProviderWithoutAClientChecksNothing(t *testing.T) {
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.build()
			sch := permissionsReplaceSchemaOf(t, r)
			values := map[string]attr.Value{
				"principal":   types.StringValue(permissionsReplaceTestPrincipal),
				"permissions": types.MapValueMust(types.StringType, map[string]attr.Value{"GENERIC_READ": types.StringValue("allow")}),
				"replace":     types.BoolValue(true),
			}
			for name, value := range tc.scope {
				values[name] = value
			}

			diags := permissionsReplaceModifyPlan(t, r, permissionsReplacePlanOf(t, sch, values), permissionsReplaceNullState(sch))

			assert.Empty(t, diags)
		})
	}
}

// All twenty resources describe replace in the same words.
func TestPermissionsReplace_theTwentyDescriptionsSayTheSame(t *testing.T) {
	pattern := regexp.MustCompile("^" + strings.Replace(regexp.QuoteMeta(permissionsReplaceDescription("SUBJECT")), "SUBJECT", ".+", 1) + "$")
	for _, tc := range permissionsReplaceResources() {
		t.Run(tc.name, func(t *testing.T) {
			sch := permissionsReplaceSchemaOf(t, tc.build())
			replace, ok := sch.Attributes["replace"].(schema.BoolAttribute)
			require.True(t, ok)
			assert.Regexp(t, pattern, replace.Description)
		})
	}
}

func TestPermissionsReplaceDescription_isTheWordingTheOriginalFourteenUse(t *testing.T) {
	assert.Equal(t,
		"When true (the default) permissions the principal holds on this token that `permissions` does not name are cleared; when false they are kept and only the named ones change.",
		permissionsReplaceDescription("this token"))
}
