//go:build all || security

package security

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	nsTokenProject  = "a1b2c3d4-0001-4000-8000-000000000001"
	nsTokenTeam     = "a1b2c3d4-0002-4000-8000-000000000002"
	nsTokenDash     = "a1b2c3d4-0003-4000-8000-000000000003"
	nsTokenOther    = "a1b2c3d4-0004-4000-8000-000000000004"
	nsTokenZeroTeam = "00000000-0000-0000-0000-000000000000"
)

func nsTokenBuild(t *testing.T, id utils.SecurityNamespaceID, ids map[string]string, c *client.AggregatedClient) (string, error) {
	t.Helper()
	template, ok := namespaceTokenTemplates[id]
	require.True(t, ok, "namespace %s has no token template", uuid.UUID(id))
	return template.BuildFunc(ids, c)
}

func TestSecurityNamespaceToken_templates(t *testing.T) {
	v := utils.SecurityNamespaceIDValues
	cases := []struct {
		name string
		ns   utils.SecurityNamespaceID
		ids  map[string]string
		want string
	}{
		{"service endpoints project", v.ServiceEndpoints, map[string]string{"project_id": nsTokenProject}, "endpoints/" + nsTokenProject},
		{"service endpoints one", v.ServiceEndpoints, map[string]string{"project_id": nsTokenProject, "service_endpoint_id": nsTokenDash}, "endpoints/" + nsTokenProject + "/" + nsTokenDash},
		{"account admin", v.AccountAdminSecurity, nil, "/Ownership"},
		{"boards external integration", v.BoardsExternalIntegration, map[string]string{"project_id": nsTokenProject}, "$/" + nsTokenProject},
		{"dashboards project", v.DashboardsPrivileges, map[string]string{"project_id": nsTokenProject}, "$/" + nsTokenProject},
		{"dashboards team", v.DashboardsPrivileges, map[string]string{"project_id": nsTokenProject, "team_id": nsTokenTeam}, "$/" + nsTokenProject + "/" + nsTokenTeam},
		{"dashboards project dashboard", v.DashboardsPrivileges, map[string]string{"project_id": nsTokenProject, "dashboard_id": nsTokenDash}, "$/" + nsTokenProject + "/" + nsTokenZeroTeam + "/" + nsTokenDash},
		{"dashboards team dashboard", v.DashboardsPrivileges, map[string]string{"project_id": nsTokenProject, "team_id": nsTokenTeam, "dashboard_id": nsTokenDash}, "$/" + nsTokenProject + "/" + nsTokenTeam + "/" + nsTokenDash},
		{"agent pool", v.DistributedTask, map[string]string{"agent_pool_id": "12"}, "AgentPools/12"},
		{"deployment pool", v.DistributedTask, map[string]string{"deployment_pool_id": "7"}, "DeploymentPools/7"},
		{"agent queues", v.DistributedTask, map[string]string{"project_id": nsTokenProject}, "AgentQueues/" + nsTokenProject},
		{"agent queue", v.DistributedTask, map[string]string{"project_id": nsTokenProject, "agent_queue_id": "3"}, "AgentQueues/" + nsTokenProject + "/3"},
		{"environments", v.Environment, map[string]string{"project_id": nsTokenProject}, "Environments/" + nsTokenProject},
		{"environment", v.Environment, map[string]string{"project_id": nsTokenProject, "environment_id": "5"}, "Environments/" + nsTokenProject + "/5"},
		{"identity project", v.Identity, map[string]string{"project_id": nsTokenProject}, nsTokenProject},
		{"identity group", v.Identity, map[string]string{"project_id": nsTokenProject, "group_id": nsTokenTeam}, nsTokenProject + "\\" + nsTokenTeam},
		{"library project", v.Library, map[string]string{"project_id": nsTokenProject}, "Library/" + nsTokenProject},
		{"library variable group", v.Library, map[string]string{"project_id": nsTokenProject, "variable_group_id": "9"}, "Library/" + nsTokenProject + "/VariableGroup/9"},
		{"meta task project", v.MetaTask, map[string]string{"project_id": nsTokenProject}, nsTokenProject},
		{"meta task", v.MetaTask, map[string]string{"project_id": nsTokenProject, "task_group_id": nsTokenDash}, nsTokenProject + "/" + nsTokenDash},
		{"meta task parent", v.MetaTask, map[string]string{"project_id": nsTokenProject, "task_group_id": nsTokenDash, "parent_task_group_id": nsTokenOther}, nsTokenProject + "/" + nsTokenOther + "/" + nsTokenDash},
		{"plan root", v.Plan, nil, "Plan"},
		{"plan project", v.Plan, map[string]string{"project_id": nsTokenProject}, "Plan/" + nsTokenProject},
		{"plan", v.Plan, map[string]string{"project_id": nsTokenProject, "plan_id": nsTokenDash}, "Plan/" + nsTokenProject + "/" + nsTokenDash},
		{"release project", v.ReleaseManagement2, map[string]string{"project_id": nsTokenProject}, nsTokenProject},
		{"release folder", v.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "path": "\\Ops\\Prod\\"}, nsTokenProject + "/Ops/Prod"},
		{"release definition in given folder", v.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "path": "/Ops", "definition_id": "12"}, nsTokenProject + "/Ops/12"},
		{"release environment", v.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "path": "\\", "definition_id": "12", "environment_id": "4"}, nsTokenProject + "/12/Environment/4"},
		{"utilization", v.UtilizationPermissions, nil, "/"},
		{"tfvc root", v.VersionControlItems, nil, "$"},
		{"tfvc project", v.VersionControlItems, map[string]string{"project_name": "Contoso Web"}, "$/Contoso Web"},
		{"tfvc path", v.VersionControlItems, map[string]string{"project_name": "Contoso Web", "path": "/src/app/"}, "$/Contoso Web/src/app"},
		{"wit administration", v.WorkItemTrackingAdministration, nil, "WorkItemTrackingPrivileges"},
		{"wit provision", v.WorkItemTrackingProvision, map[string]string{"project_id": nsTokenProject}, "$/" + nsTokenProject},
		{"workspaces root", v.Workspaces, nil, "/"},
		{"workspace", v.Workspaces, map[string]string{"workspace_name": "build01", "owner_id": nsTokenDash}, "/build01;" + nsTokenDash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := nsTokenBuild(t, tc.ns, tc.ids, nil)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSecurityNamespaceToken_templatesRejectBadInput(t *testing.T) {
	v := utils.SecurityNamespaceIDValues
	cases := []struct {
		name string
		ns   utils.SecurityNamespaceID
		ids  map[string]string
	}{
		{"service endpoint id not a guid", v.ServiceEndpoints, map[string]string{"project_id": nsTokenProject, "service_endpoint_id": "12"}},
		{"project id not a guid", v.Environment, map[string]string{"project_id": "Contoso"}},
		{"environment id not a number", v.Environment, map[string]string{"project_id": nsTokenProject, "environment_id": "x"}},
		{"environment id zero", v.Environment, map[string]string{"project_id": nsTokenProject, "environment_id": "0"}},
		{"distributed task nothing", v.DistributedTask, nil},
		{"distributed task two families", v.DistributedTask, map[string]string{"agent_pool_id": "1", "deployment_pool_id": "2"}},
		{"distributed task queue without project", v.DistributedTask, map[string]string{"agent_queue_id": "2"}},
		{"plan without project", v.Plan, map[string]string{"plan_id": nsTokenDash}},
		{"meta task parent without task", v.MetaTask, map[string]string{"project_id": nsTokenProject, "parent_task_group_id": nsTokenDash}},
		{"release environment without definition", v.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "environment_id": "4"}},
		{"tfvc path without project", v.VersionControlItems, map[string]string{"path": "src"}},
		{"workspace without owner", v.Workspaces, map[string]string{"workspace_name": "build01"}},
		{"dashboard id not a guid", v.DashboardsPrivileges, map[string]string{"project_id": nsTokenProject, "dashboard_id": "1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := nsTokenBuild(t, tc.ns, tc.ids, nil)
			require.Error(t, err)
		})
	}
}

func TestSecurityNamespaceToken_releaseDefinitionFolderFromAPI(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	releaseClient := azdosdkmocks.NewMockReleaseClient(ctrl)
	clients := &client.AggregatedClient{ReleaseClient: releaseClient, Ctx: context.Background()}

	releaseClient.EXPECT().
		GetReleaseDefinition(clients.Ctx, release.GetReleaseDefinitionArgs{Project: converter.String(nsTokenProject), DefinitionId: converter.Int(12)}).
		Return(&release.ReleaseDefinition{Path: converter.String("\\Ops\\Prod")}, nil).Times(1)
	got, err := nsTokenBuild(t, utils.SecurityNamespaceIDValues.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "definition_id": "12"}, clients)
	require.NoError(t, err)
	require.Equal(t, nsTokenProject+"/Ops/Prod/12", got)

	releaseClient.EXPECT().
		GetReleaseDefinition(clients.Ctx, release.GetReleaseDefinitionArgs{Project: converter.String(nsTokenProject), DefinitionId: converter.Int(13)}).
		Return(&release.ReleaseDefinition{Path: converter.String("\\")}, nil).Times(1)
	got, err = nsTokenBuild(t, utils.SecurityNamespaceIDValues.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "definition_id": "13"}, clients)
	require.NoError(t, err)
	require.Equal(t, nsTokenProject+"/13", got)

	releaseClient.EXPECT().
		GetReleaseDefinition(clients.Ctx, release.GetReleaseDefinitionArgs{Project: converter.String(nsTokenProject), DefinitionId: converter.Int(14)}).
		Return(nil, errors.New("boom")).Times(1)
	_, err = nsTokenBuild(t, utils.SecurityNamespaceIDValues.ReleaseManagement2, map[string]string{"project_id": nsTokenProject, "definition_id": "14"}, clients)
	require.ErrorContains(t, err, "boom")
}

func TestSecurityNamespaceToken_everyTemplateHasRequiredIdentifiersListed(t *testing.T) {
	for id, template := range namespaceTokenTemplates {
		require.NotNil(t, template.BuildFunc, "namespace %s", uuid.UUID(id))
		require.NotNil(t, template.RequiredIdentifiers, "namespace %s", uuid.UUID(id))
		require.NotNil(t, template.OptionalIdentifiers, "namespace %s", uuid.UUID(id))
	}
}

func nsTokenDescription(name string, id string) security.SecurityNamespaceDescription {
	parsed := uuid.MustParse(id)
	return security.SecurityNamespaceDescription{Name: converter.String(name), NamespaceId: &parsed}
}

func TestSecurityNamespaceToken_nameLookup(t *testing.T) {
	releaseOld := "7c7d32f7-0e86-4cd6-892e-b35dbba870bd"
	releaseNew := "c788c23e-1b46-4162-8f5e-d7585343b5de"
	namespaces := []security.SecurityNamespaceDescription{
		nsTokenDescription("Git Repositories", "2e9eb7ed-3c0a-47d4-87c1-0ffdd275fd87"),
		nsTokenDescription("ReleaseManagement", releaseOld),
		nsTokenDescription("ReleaseManagement", releaseNew),
		nsTokenDescription("Graph", "c2ee56c9-e8fa-4cdd-9d48-2c44f697a58e"),
	}

	got, err := securityNamespaceTokenIDByName(&namespaces, "git repositories")
	require.NoError(t, err)
	require.Equal(t, "2e9eb7ed-3c0a-47d4-87c1-0ffdd275fd87", got.String())

	got, err = securityNamespaceTokenIDByName(&namespaces, "ReleaseManagement")
	require.NoError(t, err)
	require.Equal(t, releaseNew, got.String(), "the namespace with a token template wins a shared name")

	_, err = securityNamespaceTokenIDByName(&namespaces, "Nope")
	require.ErrorContains(t, err, "not found")
	_, err = securityNamespaceTokenIDByName(nil, "Nope")
	require.ErrorContains(t, err, "not found")

	twins := []security.SecurityNamespaceDescription{
		nsTokenDescription("Twin", "11111111-1111-1111-1111-111111111111"),
		nsTokenDescription("Twin", "22222222-2222-2222-2222-222222222222"),
	}
	_, err = securityNamespaceTokenIDByName(&twins, "Twin")
	require.ErrorContains(t, err, "use namespace_id")
}

// ── schema validators and Read ────────────────────────────────────────────────

func nsTokenSchemaType(t *testing.T) (datasource.SchemaResponse, tftypes.Object) {
	t.Helper()
	d := NewSecurityNamespaceTokenDataSource()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp, resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
}

func nsTokenConfig(t *testing.T, set map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	schemaResp, objType := nsTokenSchemaType(t)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range set {
		values[name] = v
	}
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}
}

func nsTokenValidate(t *testing.T, attribute string, set map[string]tftypes.Value) bool {
	t.Helper()
	schemaResp, _ := nsTokenSchemaType(t)
	attr := schemaResp.Schema.Attributes[attribute]
	config := nsTokenConfig(t, set)
	var value types.String
	require.False(t, config.GetAttribute(context.Background(), path.Root(attribute), &value).HasError())

	validators := attr.(interface{ StringValidators() []validator.String }).StringValidators()
	failed := false
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root(attribute), PathExpression: path.MatchRoot(attribute), Config: config, ConfigValue: value,
		}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return !failed
}

func TestSecurityNamespaceToken_exactlyOneOfNamespaceKeys(t *testing.T) {
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	id := str("2e9eb7ed-3c0a-47d4-87c1-0ffdd275fd87")
	name := str("Git Repositories")

	require.True(t, nsTokenValidate(t, "namespace_id", map[string]tftypes.Value{"namespace_id": id}))
	require.True(t, nsTokenValidate(t, "namespace_name", map[string]tftypes.Value{"namespace_name": name}))
	require.False(t, nsTokenValidate(t, "namespace_id", map[string]tftypes.Value{"namespace_id": id, "namespace_name": name}), "both keys set")
	require.False(t, nsTokenValidate(t, "namespace_name", map[string]tftypes.Value{"namespace_id": id, "namespace_name": name}), "both keys set")
	require.False(t, nsTokenValidate(t, "namespace_name", map[string]tftypes.Value{"namespace_name": str("")}), "empty name")
	require.False(t, nsTokenValidate(t, "namespace_id", map[string]tftypes.Value{"namespace_id": str("not-a-guid")}), "bad id")
}

func nsTokenRead(t *testing.T, clients *client.AggregatedClient, set map[string]tftypes.Value) (*datasource.ReadResponse, types.String) {
	t.Helper()
	schemaResp, objType := nsTokenSchemaType(t)
	d := NewSecurityNamespaceTokenDataSource()
	d.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{ProviderData: clients}, &datasource.ConfigureResponse{})

	config := nsTokenConfig(t, set)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var token types.String
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("token"), &token).HasError())
	}
	return resp, token
}

func nsTokenIdentifiers(pairs map[string]string) tftypes.Value {
	values := map[string]tftypes.Value{}
	for k, v := range pairs {
		values[k] = tftypes.NewValue(tftypes.String, v)
	}
	return tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, values)
}

func TestSecurityNamespaceToken_readByNameWithMissingRequiredIdentifier(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	securityClient := azdosdkmocks.NewMockSecurityClient(ctrl)
	clients := &client.AggregatedClient{SecurityClient: securityClient, Ctx: context.Background()}
	namespaces := []security.SecurityNamespaceDescription{nsTokenDescription("ServiceEndpoints", "49b48001-ca20-4adc-8111-5b60c903a50c")}
	securityClient.EXPECT().QuerySecurityNamespaces(clients.Ctx, security.QuerySecurityNamespacesArgs{}).Return(&namespaces, nil).AnyTimes()

	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

	resp, token := nsTokenRead(t, clients, map[string]tftypes.Value{
		"namespace_name": str("serviceendpoints"),
		"identifiers":    nsTokenIdentifiers(map[string]string{"project_id": nsTokenProject}),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "endpoints/"+nsTokenProject, token.ValueString())

	resp, _ = nsTokenRead(t, clients, map[string]tftypes.Value{"namespace_name": str("ServiceEndpoints")})
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "project_id")

	resp, _ = nsTokenRead(t, clients, map[string]tftypes.Value{})
	require.True(t, resp.Diagnostics.HasError())
}

func TestSecurityNamespaceToken_returnIdentifierInfoForNewTemplates(t *testing.T) {
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	clients := &client.AggregatedClient{Ctx: context.Background()}
	resp, _ := nsTokenRead(t, clients, map[string]tftypes.Value{
		"namespace_id":           str("83d4c2e6-e57d-4d6e-892b-b87222b7ad20"),
		"return_identifier_info": tftypes.NewValue(tftypes.Bool, true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var required, optional types.List
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("required_identifiers"), &required).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("optional_identifiers"), &optional).HasError())
	require.Equal(t, `["project_id"]`, required.String())
	require.Equal(t, `["environment_id"]`, optional.String())
}
