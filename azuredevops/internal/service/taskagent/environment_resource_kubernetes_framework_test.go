//go:build all || resource_environment_resource_kubernetes

package taskagent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	environmentResourceKubernetesProjectID  = uuid.New()
	environmentResourceKubernetesEndpointID = uuid.New()
	environmentResourceKubernetesCreated    = time.Date(2026, 12, 4, 6, 24, 4, 286666700, time.UTC)
	environmentResourceKubernetesModified   = time.Date(2026, 12, 5, 7, 30, 0, 0, time.UTC)
)

func environmentResourceKubernetesAPI() *taskagent.KubernetesResource {
	k8s := taskagent.EnvironmentResourceTypeValues.Kubernetes
	return &taskagent.KubernetesResource{
		Id:                   converter.Int(7),
		Name:                 converter.String("k8s-a"),
		Namespace:            converter.String("prod"),
		ClusterName:          converter.String("cluster-1"),
		ServiceEndpointId:    &environmentResourceKubernetesEndpointID,
		EnvironmentReference: &taskagent.EnvironmentReference{Id: converter.Int(42)},
		Tags:                 &[]string{"b", "a"},
		Type:                 &k8s,
		CreatedBy:            &webapi.IdentityRef{DisplayName: converter.String("Creator One")},
		CreatedOn:            &azuredevops.Time{Time: environmentResourceKubernetesCreated},
		LastModifiedBy:       &webapi.IdentityRef{DisplayName: converter.String("Editor Two")},
		LastModifiedOn:       &azuredevops.Time{Time: environmentResourceKubernetesModified},
	}
}

func environmentResourceKubernetesFixture(t *testing.T) (*EnvironmentResourceKubernetes, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	return &EnvironmentResourceKubernetes{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}, m
}

func environmentResourceKubernetesSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&EnvironmentResourceKubernetes{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func environmentResourceKubernetesDataSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	(&EnvironmentResourceKubernetesDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func environmentResourceKubernetesTags(t *testing.T, vals ...string) types.Set {
	t.Helper()
	set, diags := flattenStringSetAttr(context.Background(), vals)
	require.False(t, diags.HasError())
	return set
}

func environmentResourceKubernetesPlanModel(t *testing.T) environmentResourceKubernetesModel {
	return environmentResourceKubernetesModel{
		ID:                types.StringUnknown(),
		ProjectID:         types.StringValue(environmentResourceKubernetesProjectID.String()),
		EnvironmentID:     types.Int64Value(42),
		ServiceEndpointID: types.StringValue(environmentResourceKubernetesEndpointID.String()),
		Name:              types.StringValue("k8s-a"),
		Namespace:         types.StringValue("prod"),
		ClusterName:       types.StringValue("cluster-1"),
		Tags:              environmentResourceKubernetesTags(t, "a", "b"),
		Type:              types.StringUnknown(),
		CreatedBy:         types.StringUnknown(),
		CreatedOn:         types.StringUnknown(),
		LastModifiedBy:    types.StringUnknown(),
		LastModifiedOn:    types.StringUnknown(),
	}
}

func environmentResourceKubernetesStateModel(t *testing.T) environmentResourceKubernetesModel {
	model := environmentResourceKubernetesPlanModel(t)
	model.ID = types.StringValue("7")
	return model
}

func environmentResourceKubernetesEmptyState(sch rschema.Schema) tfsdk.State {
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
}

func environmentResourceKubernetesStateOf(t *testing.T, sch rschema.Schema, model environmentResourceKubernetesModel) tfsdk.State {
	t.Helper()
	state := environmentResourceKubernetesEmptyState(sch)
	require.False(t, state.Set(context.Background(), &model).HasError())
	return state
}

func TestEnvironmentResourceKubernetes_SchemaComputedFields(t *testing.T) {
	for _, name := range []string{"type", "created_by", "created_on", "last_modified_by", "last_modified_on"} {
		ra, ok := environmentResourceKubernetesSchema(t).Attributes[name]
		require.True(t, ok, "resource lacks %s", name)
		assert.True(t, ra.IsComputed() && !ra.IsRequired() && !ra.IsOptional(), "resource %s must be computed only", name)
		da, ok := environmentResourceKubernetesDataSchema(t).Attributes[name]
		require.True(t, ok, "data source lacks %s", name)
		assert.True(t, da.IsComputed() && !da.IsRequired() && !da.IsOptional(), "data source %s must be computed only", name)
	}
}

func environmentResourceKubernetesRejects(vs []validator.String, value string) bool {
	failed := false
	for _, v := range vs {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("attr"), PathExpression: path.MatchRoot("attr"), ConfigValue: types.StringValue(value),
		}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestEnvironmentResourceKubernetes_UUIDValidators(t *testing.T) {
	for _, attrName := range []string{"project_id", "service_endpoint_id"} {
		vs := environmentResourceKubernetesSchema(t).Attributes[attrName].(rschema.StringAttribute).Validators
		require.NotEmpty(t, vs, attrName)
		assert.False(t, environmentResourceKubernetesRejects(vs, uuid.NewString()), attrName)
		for _, bad := range []string{"", "not-a-uuid", "my-project", uuid.NewString() + "x"} {
			assert.True(t, environmentResourceKubernetesRejects(vs, bad), "%s %q must be rejected", attrName, bad)
		}
	}
	dvs := environmentResourceKubernetesDataSchema(t).Attributes["project_id"].(dsschema.StringAttribute).Validators
	assert.True(t, environmentResourceKubernetesRejects(dvs, "not-a-uuid"))
	assert.False(t, environmentResourceKubernetesRejects(dvs, uuid.NewString()))
}

func TestEnvironmentResourceKubernetes_TagElementsMustBeNonEmpty(t *testing.T) {
	vs := environmentResourceKubernetesSchema(t).Attributes["tags"].(rschema.SetAttribute).Validators
	require.NotEmpty(t, vs)
	run := func(tags types.Set) bool {
		failed := false
		for _, v := range vs {
			resp := &validator.SetResponse{}
			v.ValidateSet(context.Background(), validator.SetRequest{
				Path: path.Root("tags"), PathExpression: path.MatchRoot("tags"), ConfigValue: tags,
			}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, run(environmentResourceKubernetesTags(t, "a", "b")))
	assert.False(t, run(environmentResourceKubernetesTags(t)))
	assert.True(t, run(environmentResourceKubernetesTags(t, "a", "")))
}

func TestEnvironmentResourceKubernetes_CreateBuildsStateFromResponse(t *testing.T) {
	r, m := environmentResourceKubernetesFixture(t)
	// A read straight after the write is not issued: GetKubernetesResource has no expectation,
	// so gomock fails the test if Create calls it (the stale-read case).
	m.EXPECT().AddKubernetesResourcExistingEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.AddKubernetesResourceArgsExistingEndpoint) (*taskagent.KubernetesResource, error) {
			assert.Equal(t, 42, *args.EnvironmentId)
			assert.Equal(t, environmentResourceKubernetesEndpointID, *args.CreateParameters.ServiceEndpointId)
			return environmentResourceKubernetesAPI(), nil
		},
	)

	sch := environmentResourceKubernetesSchema(t)
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	planModel := environmentResourceKubernetesPlanModel(t)
	require.False(t, plan.Set(context.Background(), &planModel).HasError())

	resp := &resource.CreateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentResourceKubernetesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, "kubernetes", got.Type.ValueString())
	assert.Equal(t, "Creator One", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T06:24:04.2866667Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Editor Two", got.LastModifiedBy.ValueString())
	assert.Equal(t, "2026-12-05T07:30:00Z", got.LastModifiedOn.ValueString())
	assert.True(t, planModel.Tags.Equal(got.Tags))
}

func TestEnvironmentResourceKubernetes_CreateKeepsWrittenValuesTheResponseOmits(t *testing.T) {
	r, m := environmentResourceKubernetesFixture(t)
	sparse := &taskagent.KubernetesResource{Id: converter.Int(7), Name: converter.String("k8s-a")}
	m.EXPECT().AddKubernetesResourcExistingEndpoint(gomock.Any(), gomock.Any()).Return(sparse, nil)

	sch := environmentResourceKubernetesSchema(t)
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	planModel := environmentResourceKubernetesPlanModel(t)
	require.False(t, plan.Set(context.Background(), &planModel).HasError())

	resp := &resource.CreateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentResourceKubernetesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, planModel.Tags.Equal(got.Tags), "written tags are kept")
	assert.Equal(t, "cluster-1", got.ClusterName.ValueString())
	assert.False(t, got.CreatedBy.IsUnknown(), "computed values are never left unknown")
	assert.Equal(t, "", got.Type.ValueString())
}

func TestEnvironmentResourceKubernetes_CreateFailsWithoutAnId(t *testing.T) {
	r, m := environmentResourceKubernetesFixture(t)
	m.EXPECT().AddKubernetesResourcExistingEndpoint(gomock.Any(), gomock.Any()).Return(&taskagent.KubernetesResource{}, nil)

	sch := environmentResourceKubernetesSchema(t)
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}
	planModel := environmentResourceKubernetesPlanModel(t)
	require.False(t, plan.Set(context.Background(), &planModel).HasError())

	resp := &resource.CreateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestEnvironmentResourceKubernetes_ReadPopulatesComputedFields(t *testing.T) {
	r, m := environmentResourceKubernetesFixture(t)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetKubernetesResourceArgs) (*taskagent.KubernetesResource, error) {
			assert.Equal(t, 7, *args.ResourceId)
			return environmentResourceKubernetesAPI(), nil
		},
	)

	sch := environmentResourceKubernetesSchema(t)
	state := environmentResourceKubernetesStateModel(t)
	resp := &resource.ReadResponse{State: environmentResourceKubernetesStateOf(t, sch, state)}
	r.Read(context.Background(), resource.ReadRequest{State: environmentResourceKubernetesStateOf(t, sch, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentResourceKubernetesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "kubernetes", got.Type.ValueString())
	assert.Equal(t, "Creator One", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-05T07:30:00Z", got.LastModifiedOn.ValueString())
}

func TestEnvironmentResourceKubernetes_ReadRemovesDeletedResourceButNotOnOtherErrors(t *testing.T) {
	sch := environmentResourceKubernetesSchema(t)
	state := environmentResourceKubernetesStateModel(t)

	r, m := environmentResourceKubernetesFixture(t)
	notFound := http.StatusNotFound
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &notFound})
	resp := &resource.ReadResponse{State: environmentResourceKubernetesStateOf(t, sch, state)}
	r.Read(context.Background(), resource.ReadRequest{State: environmentResourceKubernetesStateOf(t, sch, state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")

	r, m = environmentResourceKubernetesFixture(t)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp = &resource.ReadResponse{State: environmentResourceKubernetesStateOf(t, sch, state)}
	r.Read(context.Background(), resource.ReadRequest{State: environmentResourceKubernetesStateOf(t, sch, state)}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestEnvironmentResourceKubernetes_ParseImportID(t *testing.T) {
	pid := uuid.NewString()
	gotProject, gotEnv, gotRes, err := parseEnvironmentResourceKubernetesImportID(pid + "/42/7")
	require.NoError(t, err)
	assert.Equal(t, pid, gotProject)
	assert.Equal(t, 42, gotEnv)
	assert.Equal(t, 7, gotRes)

	for _, bad := range []string{"", "42/7", pid, pid + "/42", pid + "/42/7/9", "name/42/7", pid + "/x/7", pid + "/42/y", pid + "/-1/7", pid + "/42/-1"} {
		_, _, _, err := parseEnvironmentResourceKubernetesImportID(bad)
		assert.Error(t, err, "%q must be rejected", bad)
	}
}

func TestEnvironmentResourceKubernetes_ImportState(t *testing.T) {
	sch := environmentResourceKubernetesSchema(t)
	importID := environmentResourceKubernetesProjectID.String() + "/42/7"

	r, m := environmentResourceKubernetesFixture(t)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetKubernetesResourceArgs) (*taskagent.KubernetesResource, error) {
			assert.Equal(t, environmentResourceKubernetesProjectID.String(), *args.Project)
			assert.Equal(t, 42, *args.EnvironmentId)
			assert.Equal(t, 7, *args.ResourceId)
			return environmentResourceKubernetesAPI(), nil
		},
	)
	resp := &resource.ImportStateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: importID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentResourceKubernetesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(42), got.EnvironmentID.ValueInt64())
	assert.Equal(t, "k8s-a", got.Name.ValueString())
	assert.Equal(t, "prod", got.Namespace.ValueString())
	assert.Equal(t, environmentResourceKubernetesEndpointID.String(), got.ServiceEndpointID.ValueString())

	r, m = environmentResourceKubernetesFixture(t)
	notFound := http.StatusNotFound
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &notFound})
	resp = &resource.ImportStateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: importID}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "importing a missing resource is an error")

	r, _ = environmentResourceKubernetesFixture(t)
	resp = &resource.ImportStateResponse{State: environmentResourceKubernetesEmptyState(sch)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "garbage"}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// --- data source ---------------------------------------------------------------------------

func environmentResourceKubernetesDataConfig(t *testing.T, resourceID *int64, name *string) tfsdk.Config {
	t.Helper()
	sch := environmentResourceKubernetesDataSchema(t)
	typ := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for k, at := range typ.AttributeTypes {
		vals[k] = tftypes.NewValue(at, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, environmentResourceKubernetesProjectID.String())
	vals["environment_id"] = tftypes.NewValue(tftypes.Number, 42)
	if resourceID != nil {
		vals["resource_id"] = tftypes.NewValue(tftypes.Number, *resourceID)
	}
	if name != nil {
		vals["name"] = tftypes.NewValue(tftypes.String, *name)
	}
	return tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(typ, vals)}
}

func environmentResourceKubernetesDataFixture(t *testing.T) (*EnvironmentResourceKubernetesDataSource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	m := azdosdkmocks.NewMockTaskagentClient(gomock.NewController(t))
	return &EnvironmentResourceKubernetesDataSource{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}, m
}

func environmentResourceKubernetesDataRead(t *testing.T, d *EnvironmentResourceKubernetesDataSource, resourceID *int64, name *string) (*datasource.ReadResponse, environmentResourceKubernetesDataModel) {
	t.Helper()
	sch := environmentResourceKubernetesDataSchema(t)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: environmentResourceKubernetesDataConfig(t, resourceID, name)}, resp)
	var got environmentResourceKubernetesDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func environmentResourceKubernetesEnvironment() *taskagent.EnvironmentInstance {
	k8s := taskagent.EnvironmentResourceTypeValues.Kubernetes
	vm := taskagent.EnvironmentResourceTypeValues.VirtualMachine
	return &taskagent.EnvironmentInstance{
		Id: converter.Int(42),
		Resources: &[]taskagent.EnvironmentResourceReference{
			{Id: converter.Int(3), Name: converter.String("shared"), Type: &vm},
			{Id: converter.Int(7), Name: converter.String("k8s-a"), Type: &k8s},
			{Id: converter.Int(8), Name: converter.String("shared"), Type: &k8s},
		},
	}
}

func TestEnvironmentResourceKubernetesDataSource_ReadByID(t *testing.T) {
	d, m := environmentResourceKubernetesDataFixture(t)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(environmentResourceKubernetesAPI(), nil)
	id := int64(7)
	resp, got := environmentResourceKubernetesDataRead(t, d, &id, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "7", got.ID.ValueString())
	assert.Equal(t, int64(7), got.ResourceID.ValueInt64())
	assert.Equal(t, "k8s-a", got.Name.ValueString())
	assert.Equal(t, "prod", got.Namespace.ValueString())
	assert.Equal(t, "cluster-1", got.ClusterName.ValueString())
	assert.Equal(t, environmentResourceKubernetesEndpointID.String(), got.ServiceEndpointID.ValueString())
	assert.Equal(t, "kubernetes", got.Type.ValueString())
	assert.Equal(t, "Creator One", got.CreatedBy.ValueString())
	assert.Len(t, got.Tags.Elements(), 2)
}

func TestEnvironmentResourceKubernetesDataSource_ReadByName(t *testing.T) {
	d, m := environmentResourceKubernetesDataFixture(t)
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentByIdArgs) (*taskagent.EnvironmentInstance, error) {
			require.NotNil(t, args.Expands)
			assert.Equal(t, taskagent.EnvironmentExpandsValues.ResourceReferences, *args.Expands)
			return environmentResourceKubernetesEnvironment(), nil
		},
	)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetKubernetesResourceArgs) (*taskagent.KubernetesResource, error) {
			assert.Equal(t, 7, *args.ResourceId)
			return environmentResourceKubernetesAPI(), nil
		},
	)
	name := "k8s-a"
	resp, got := environmentResourceKubernetesDataRead(t, d, nil, &name)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, int64(7), got.ResourceID.ValueInt64())
	assert.Equal(t, "k8s-a", got.Name.ValueString())
}

func TestEnvironmentResourceKubernetesDataSource_ReadByNameErrors(t *testing.T) {
	cases := map[string]string{
		"unknown name":   "nope",
		"ambiguous name": "shared-twice",
	}
	for label, name := range cases {
		t.Run(label, func(t *testing.T) {
			d, m := environmentResourceKubernetesDataFixture(t)
			env := environmentResourceKubernetesEnvironment()
			if label == "ambiguous name" {
				k8s := taskagent.EnvironmentResourceTypeValues.Kubernetes
				*env.Resources = append(*env.Resources,
					taskagent.EnvironmentResourceReference{Id: converter.Int(9), Name: converter.String(name), Type: &k8s},
					taskagent.EnvironmentResourceReference{Id: converter.Int(10), Name: converter.String(name), Type: &k8s})
			}
			m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).Return(env, nil)
			resp, _ := environmentResourceKubernetesDataRead(t, d, nil, &name)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestEnvironmentResourceKubernetesDataSource_ReadByNameIgnoresOtherResourceTypes(t *testing.T) {
	d, m := environmentResourceKubernetesDataFixture(t)
	vm := taskagent.EnvironmentResourceTypeValues.VirtualMachine
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).Return(&taskagent.EnvironmentInstance{
		Id: converter.Int(42),
		Resources: &[]taskagent.EnvironmentResourceReference{
			{Id: converter.Int(3), Name: converter.String("only-a-vm"), Type: &vm},
		},
	}, nil)
	name := "only-a-vm"
	resp, _ := environmentResourceKubernetesDataRead(t, d, nil, &name)
	assert.True(t, resp.Diagnostics.HasError(), "a virtual machine resource is not a Kubernetes resource")
}

func TestEnvironmentResourceKubernetesDataSource_NotFoundAndErrors(t *testing.T) {
	id := int64(7)

	d, m := environmentResourceKubernetesDataFixture(t)
	notFound := http.StatusNotFound
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &notFound})
	resp, _ := environmentResourceKubernetesDataRead(t, d, &id, nil)
	assert.True(t, resp.Diagnostics.HasError())

	d, m = environmentResourceKubernetesDataFixture(t)
	m.EXPECT().GetKubernetesResource(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, _ = environmentResourceKubernetesDataRead(t, d, &id, nil)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestEnvironmentResourceKubernetesDataSource_LookupKeyValidation(t *testing.T) {
	sch := environmentResourceKubernetesDataSchema(t)
	one, minusOne := int64(1), int64(-1)
	nm := "k8s-a"
	cases := []struct {
		label     string
		id        *int64
		name      *string
		wantError bool
	}{
		{"neither key", nil, nil, true},
		{"both keys", &one, &nm, true},
		{"id only", &one, nil, false},
		{"name only", nil, &nm, false},
		{"negative id", &minusOne, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			cfg := environmentResourceKubernetesDataConfig(t, tc.id, tc.name)
			failed := false

			idVal := types.Int64Null()
			if tc.id != nil {
				idVal = types.Int64Value(*tc.id)
			}
			for _, v := range sch.Attributes["resource_id"].(dsschema.Int64Attribute).Validators {
				resp := &validator.Int64Response{}
				v.ValidateInt64(context.Background(), validator.Int64Request{
					Path: path.Root("resource_id"), PathExpression: path.MatchRoot("resource_id"), Config: cfg, ConfigValue: idVal,
				}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			nameVal := types.StringNull()
			if tc.name != nil {
				nameVal = types.StringValue(*tc.name)
			}
			for _, v := range sch.Attributes["name"].(dsschema.StringAttribute).Validators {
				resp := &validator.StringResponse{}
				v.ValidateString(context.Background(), validator.StringRequest{
					Path: path.Root("name"), PathExpression: path.MatchRoot("name"), Config: cfg, ConfigValue: nameVal,
				}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, tc.wantError, failed)
		})
	}
}
