//go:build all || permissions

package permissions

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The types whose token is built from their attributes alone (no lookup), with the scope values of a test.
func aclPermissionsPlainSpecs() map[string]struct {
	spec  aclPermissionsSpec
	scope map[string]string
} {
	const project = libraryPermissionsTestProject
	const uuid = "aaaaaaaa-0000-0000-0000-000000000001"
	return map[string]struct {
		spec  aclPermissionsSpec
		scope map[string]string
	}{
		"library":         {libraryPermissionsSpec(), map[string]string{"project_id": project}},
		"variable_group":  {variableGroupPermissionsSpec(), map[string]string{"project_id": project, "variable_group_id": "7"}},
		"serviceendpoint": {serviceendpointPermissionsSpec(), map[string]string{"project_id": project, "serviceendpoint_id": uuid}},
		"servicehook":     {servicehookPermissionsSpec(), map[string]string{"project_id": project}},
		"git":             {gitPermissionsSpec(), map[string]string{"project_id": project, "repository_id": uuid}},
		"project":         {projectPermissionsSpec(), map[string]string{"project_id": project}},
		"tagging":         {taggingPermissionsSpec(), map[string]string{"project_id": project}},
	}
}

// aclPermissionsTestState is a state of the spec's resource holding the test group's permissions.
func aclPermissionsTestState(t *testing.T, spec aclPermissionsSpec, scope map[string]string, perms map[string]string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	sch := spec.resourceSchema(ctx)
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	permMap, diags := types.MapValueFrom(ctx, types.StringType, perms)
	require.False(t, diags.HasError())
	set := func(name string, value interface{}) {
		require.False(t, state.SetAttribute(ctx, path.Root(name), value).HasError(), name)
	}
	set("id", "token/"+libraryPermissionsTestGroup)
	set("principal", libraryPermissionsTestGroup)
	set("permissions", permMap)
	set("replace", true)
	for name, value := range scope {
		set(name, value)
	}
	return state
}

func aclPermissionsTestResource(t *testing.T, spec aclPermissionsSpec, f *libraryPermissionsFakes) *aclPermissionsResource {
	t.Helper()
	return &aclPermissionsResource{spec: spec, client: f.client}
}

// Decision 1: a resource that manages only "notset" survives a token with no ACL, for every type.
func TestACLPermissionsDecisions_readKeepsAResourceThatOnlyManagesNotSet(t *testing.T) {
	for name, c := range aclPermissionsPlainSpecs() {
		t.Run(name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil)
			state := aclPermissionsTestState(t, c.spec, c.scope, map[string]string{"View": "notset"})
			resp := resource.ReadResponse{State: state}
			aclPermissionsTestResource(t, c.spec, f).Read(context.Background(), resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, resp.State.Raw.IsNull())
		})
	}
}

// Decision 2: the wait accepts an absent ACL when only "notset" was written, for every type.
func TestACLPermissionsDecisions_waitAcceptsAnAbsentACLForNotSetOnly(t *testing.T) {
	for name, c := range aclPermissionsPlainSpecs() {
		t.Run(name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()
			sn, err := c.spec.Namespace(context.Background(), f.client, c.scope)
			require.NoError(t, err)
			_, err = aclPermissionsWait(context.Background(), sn, libraryPermissionsTestGroup, aclPermissionsNotSetOnly("View"), true, 50*time.Millisecond, time.Millisecond)
			assert.NoError(t, err)
		})
	}
}

// Decision 3: a 404 reading the principal's entry removes the resource, for every type.
func TestACLPermissionsDecisions_readRemovesTheResourceOnA404(t *testing.T) {
	for name, c := range aclPermissionsPlainSpecs() {
		t.Run(name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			notFound := azuredevops.WrappedError{StatusCode: converter.Int(http.StatusNotFound)}
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(nil, notFound)
			state := aclPermissionsTestState(t, c.spec, c.scope, map[string]string{"View": "allow"})
			resp := resource.ReadResponse{State: state}
			aclPermissionsTestResource(t, c.spec, f).Read(context.Background(), resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

// Decision 4: after an import the id is the canonical token and principal the service reports: a git branch
// written with upper-case hex comes back in the encoding the provider builds the token with.
func TestACLPermissionsDecisions_importIDIsTheCanonicalToken(t *testing.T) {
	f := newLibraryPermissionsFakes(t)
	f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).
		Return(libraryPermissionsACL(libraryPermissionsBitView, 0, nil, true), nil)
	spec := gitPermissionsSpec()
	const project, repo = libraryPermissionsTestProject, "aaaaaaaa-0000-0000-0000-000000000001"
	canonical, err := buildGitToken(project, repo, "main")
	require.NoError(t, err)
	upper := canonical[:strings.LastIndex(canonical, "/")+1] + strings.ToUpper(canonical[strings.LastIndex(canonical, "/")+1:])
	require.NotEqual(t, canonical, upper)

	sch := spec.resourceSchema(context.Background())
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	aclPermissionsTestResource(t, spec, f).ImportState(context.Background(), resource.ImportStateRequest{ID: upper + "/" + libraryPermissionsTestGroup}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Equal(t, canonical+"/"+libraryPermissionsTestGroup, id.ValueString())
}

// Decision 5: every type describes its id the same way.
func TestACLPermissionsDecisions_theIDHasOneDescription(t *testing.T) {
	for name, spec := range aclPermissionsSpecsUnderTest() {
		idAttribute, ok := spec.resourceSchema(context.Background()).Attributes["id"].(schema.StringAttribute)
		require.True(t, ok, name)
		assert.Equal(t, aclPermissionsIDDescription, idAttribute.Description, name)
	}
	for name, spec := range scopedPermissionsSpecsUnderTest() {
		res := &scopedPermissionsResource{spec: spec}
		var resp resource.SchemaResponse
		res.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		idAttribute, ok := resp.Schema.Attributes["id"].(schema.StringAttribute)
		require.True(t, ok, name)
		assert.Equal(t, aclPermissionsIDDescription, idAttribute.Description, name)
	}
}

// Decision 6: changing a scope attribute from null to a value replaces the resource (the stock RequiresReplace),
// for the principal and every scope attribute of every type.
func TestACLPermissionsDecisions_scopeAttributesReplaceFromNull(t *testing.T) {
	check := func(t *testing.T, label string, attribute schema.Attribute) {
		stringAttribute, ok := attribute.(schema.StringAttribute)
		if !ok || len(stringAttribute.PlanModifiers) == 0 {
			return
		}
		raw := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{"x": tftypes.String}}, map[string]tftypes.Value{"x": tftypes.NewValue(tftypes.String, "state")})
		for _, modifier := range stringAttribute.PlanModifiers {
			req := planmodifier.StringRequest{
				State:       tfsdk.State{Raw: raw},
				Plan:        tfsdk.Plan{Raw: raw},
				StateValue:  types.StringNull(),
				PlanValue:   types.StringValue("value"),
				ConfigValue: types.StringValue("value"),
			}
			resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
			modifier.PlanModifyString(context.Background(), req, resp)
			if resp.RequiresReplace {
				return
			}
		}
		assert.Failf(t, "no replacement", "%s: null to a value must replace", label)
	}
	for name, spec := range aclPermissionsSpecsUnderTest() {
		s := spec.resourceSchema(context.Background())
		check(t, name+".principal", s.Attributes["principal"])
		for _, scope := range spec.Scope {
			check(t, name+"."+scope.Name, scope.Attribute)
		}
	}
	for name, spec := range scopedPermissionsSpecsUnderTest() {
		res := &scopedPermissionsResource{spec: spec}
		var resp resource.SchemaResponse
		res.Schema(context.Background(), resource.SchemaRequest{}, &resp)
		check(t, name+".principal", resp.Schema.Attributes["principal"])
		for _, scopeName := range spec.ScopeNames {
			check(t, name+"."+scopeName, resp.Schema.Attributes[scopeName])
		}
	}
}

// Decision 7: one import diagnostic summary, and an import sets replace, for every scoped type.
func TestACLPermissionsDecisions_scopedImportWordingAndReplace(t *testing.T) {
	for name, spec := range scopedPermissionsSpecsUnderTest() {
		t.Run(name, func(t *testing.T) {
			res := &scopedPermissionsResource{spec: spec}
			var schemaResp resource.SchemaResponse
			res.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
			sch := schemaResp.Schema
			resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
			res.ImportState(context.Background(), resource.ImportStateRequest{ID: "not an id"}, &resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		})
	}
	res := &scopedPermissionsResource{spec: releaseFolderPermissionsSpec()}
	var schemaResp resource.SchemaResponse
	res.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	sch := schemaResp.Schema
	resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	res.ImportState(context.Background(), resource.ImportStateRequest{ID: libraryPermissionsTestProject + "/Team/" + libraryPermissionsTestGroup}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var replace types.Bool
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("replace"), &replace).HasError())
	assert.True(t, replace.ValueBool())
}

// Decision 8: a resource that was never configured reports it instead of panicking, for every type.
func TestACLPermissionsDecisions_anUnconfiguredClientIsReported(t *testing.T) {
	ctx := context.Background()
	for name, c := range aclPermissionsPlainSpecs() {
		t.Run(name, func(t *testing.T) {
			state := aclPermissionsTestState(t, c.spec, c.scope, map[string]string{"View": "allow"})
			r := &aclPermissionsResource{spec: c.spec}
			read := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &read)
			assert.True(t, read.Diagnostics.HasError())
			del := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &del)
			assert.True(t, del.Diagnostics.HasError())
			imp := resource.ImportStateResponse{State: state}
			r.ImportState(ctx, resource.ImportStateRequest{ID: "x/" + libraryPermissionsTestGroup}, &imp)
			assert.True(t, imp.Diagnostics.HasError())
		})
	}
}

// aclPermissionsNotSetOnly is the write of one permission set to "notset".
func aclPermissionsNotSetOnly(action string) map[securityhelper.ActionName]securityhelper.PermissionType {
	return map[securityhelper.ActionName]securityhelper.PermissionType{securityhelper.ActionName(action): securityhelper.PermissionTypeValues.NotSet}
}

// scopedPermissionsSpecsUnderTest are the types that are a scopedPermissionsSpec.
func scopedPermissionsSpecsUnderTest() map[string]scopedPermissionsSpec {
	return map[string]scopedPermissionsSpec{
		"agent_pool":     agentPoolPermissionsSpec(),
		"environment":    environmentPermissionsSpec(),
		"release_folder": releaseFolderPermissionsSpec(),
		"secure_file":    secureFilePermissionsSpec(),
		"task_group":     taskGroupPermissionsSpec(),
		"tfvc":           tfvcPermissionsSpec(),
	}
}

// Decision 7: every typed type words a malformed import ID the same way.
func TestACLPermissionsDecisions_importSummaryIsOneWording(t *testing.T) {
	for name, spec := range aclPermissionsSpecsUnderTest() {
		t.Run(name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			sch := spec.resourceSchema(context.Background())
			resp := resource.ImportStateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
			aclPermissionsTestResource(t, spec, f).ImportState(context.Background(), resource.ImportStateRequest{ID: "not an id"}, &resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

// Decision 9: a principal the service knows no identity for is gone: Read removes the resource, an import refuses it.
func TestACLPermissionsDecisions_anUnknownPrincipalIsGone(t *testing.T) {
	for name, c := range aclPermissionsPlainSpecs() {
		t.Run(name, func(t *testing.T) {
			f := newLibraryPermissionsFakes(t)
			ident := azdosdkmocks.NewMockIdentityClient(gomock.NewController(t))
			ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).Return(&[]identity.Identity{}, nil).AnyTimes()
			f.client.IdentityClient = ident
			state := aclPermissionsTestState(t, c.spec, c.scope, map[string]string{"View": "allow"})
			resp := resource.ReadResponse{State: state}
			aclPermissionsTestResource(t, c.spec, f).Read(context.Background(), resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

// Every permissions resource has the timeouts block (create and update), and every data source describes its id the same way.
func TestACLPermissionsDecisions_oneTimeoutsBlockAndOneDataSourceID(t *testing.T) {
	ctx := context.Background()
	for name, spec := range scopedPermissionsSpecsUnderTest() {
		res := &scopedPermissionsResource{spec: spec}
		var resp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &resp)
		assert.Contains(t, resp.Schema.Attributes, "timeouts", name)
	}
	for name, spec := range aclPermissionsSpecsUnderTest() {
		idAttribute, ok := spec.dataSourceSchema().Attributes["id"].(datasourceschema.StringAttribute)
		require.True(t, ok, name)
		assert.Equal(t, "`<acl token>/<principal>`, the same ID `betterado_"+name+"_permissions` uses.", idAttribute.Description, name)
	}
}
