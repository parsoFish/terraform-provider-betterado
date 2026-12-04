//go:build all || resource_environment

package taskagent

import (
	"context"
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
	testEnvProjectID = uuid.New()
	testEnvCreated   = time.Date(2026, 12, 4, 6, 24, 4, 286666700, time.UTC)
	testEnvModified  = time.Date(2026, 12, 5, 7, 30, 0, 0, time.UTC)
)

func apiEnvironment() *taskagent.EnvironmentInstance {
	k8s := taskagent.EnvironmentResourceTypeValues.Kubernetes
	vm := taskagent.EnvironmentResourceTypeValues.VirtualMachine
	return &taskagent.EnvironmentInstance{
		Id:             converter.Int(42),
		Name:           converter.String("env-one"),
		Description:    converter.String("about"),
		Project:        &taskagent.ProjectReference{Id: &testEnvProjectID},
		CreatedBy:      &webapi.IdentityRef{DisplayName: converter.String("Creator One")},
		CreatedOn:      &azuredevops.Time{Time: testEnvCreated},
		LastModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Editor Two")},
		LastModifiedOn: &azuredevops.Time{Time: testEnvModified},
		Resources: &[]taskagent.EnvironmentResourceReference{
			{Id: converter.Int(9), Name: converter.String("vm-b"), Type: &vm, Tags: &[]string{"web"}},
			{Id: converter.Int(3), Name: converter.String("k8s-a"), Type: &k8s},
		},
	}
}

func newEnvironmentResource(t *testing.T) (*EnvironmentResource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTaskagentClient(ctrl)
	return &EnvironmentResource{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}, m
}

func TestEnvironmentResource_ReadPopulatesComputedFields(t *testing.T) {
	r, m := newEnvironmentResource(t)
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentByIdArgs) (*taskagent.EnvironmentInstance, error) {
			require.NotNil(t, args.Expands, "resource references must be requested")
			assert.Equal(t, taskagent.EnvironmentExpandsValues.ResourceReferences, *args.Expands)
			return apiEnvironment(), nil
		},
	)

	model := environmentModel{ID: types.StringValue("42"), ProjectID: types.StringValue(testEnvProjectID.String())}
	diags := r.readIntoModel(&model)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "Creator One", model.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T06:24:04.2866667Z", model.CreatedOn.ValueString())
	assert.Equal(t, "Editor Two", model.LastModifiedBy.ValueString())
	assert.Equal(t, "2026-12-05T07:30:00Z", model.LastModifiedOn.ValueString())

	require.Len(t, model.Resources.Elements(), 2)
	first := model.Resources.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.Int64Value(3), first["id"], "resources are ordered by id")
	assert.Equal(t, types.StringValue("k8s-a"), first["name"])
	assert.Equal(t, types.StringValue("kubernetes"), first["type"])
	assert.Empty(t, first["tags"].(types.Set).Elements())
	second := model.Resources.Elements()[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("virtualMachine"), second["type"])
	assert.Len(t, second["tags"].(types.Set).Elements(), 1)
}

func TestEnvironmentResource_ReadWithoutComputedFields(t *testing.T) {
	r, m := newEnvironmentResource(t)
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).Return(
		&taskagent.EnvironmentInstance{Id: converter.Int(42), Name: converter.String("bare")}, nil,
	)

	model := environmentModel{ID: types.StringValue("42"), ProjectID: types.StringValue(testEnvProjectID.String())}
	diags := r.readIntoModel(&model)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "", model.CreatedBy.ValueString())
	assert.Equal(t, "", model.LastModifiedOn.ValueString())
	assert.False(t, model.Resources.IsNull())
	assert.Empty(t, model.Resources.Elements())
}

func resourceSchemaOf(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&EnvironmentResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func dataSourceSchemaOf(t *testing.T) dsschema.Schema {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	(&EnvironmentDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func TestEnvironmentSchemas_ComputedFields(t *testing.T) {
	for _, name := range []string{"created_by", "created_on", "last_modified_by", "last_modified_on", "resources"} {
		ra, ok := resourceSchemaOf(t).Attributes[name]
		require.True(t, ok, "resource lacks %s", name)
		assert.True(t, ra.IsComputed() && !ra.IsRequired() && !ra.IsOptional(), "resource %s must be computed only", name)
		da, ok := dataSourceSchemaOf(t).Attributes[name]
		require.True(t, ok, "data source lacks %s", name)
		assert.True(t, da.IsComputed() && !da.IsRequired() && !da.IsOptional(), "data source %s must be computed only", name)
	}
}

// runStringValidators runs the validators against value; cfg is only needed by validators that
// look at other attributes.
func runStringValidators(t *testing.T, vs []validator.String, value string, cfg ...tfsdk.Config) bool {
	t.Helper()
	failed := false
	var config tfsdk.Config
	if len(cfg) > 0 {
		config = cfg[0]
	}
	for _, v := range vs {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("name"), PathExpression: path.MatchRoot("name"), Config: config, ConfigValue: types.StringValue(value),
		}, resp)
		failed = failed || resp.Diagnostics.HasError()
	}
	return failed
}

func TestEnvironmentResource_ProjectIDMustBeUUID(t *testing.T) {
	vs := resourceSchemaOf(t).Attributes["project_id"].(rschema.StringAttribute).Validators
	require.NotEmpty(t, vs)
	assert.False(t, runStringValidators(t, vs, uuid.NewString()))
	for _, bad := range []string{"not-a-uuid", "", "my-project", uuid.NewString() + "x"} {
		assert.True(t, runStringValidators(t, vs, bad), "%q must be rejected", bad)
	}
}

func TestEnvironmentResource_NameValidation(t *testing.T) {
	vs := resourceSchemaOf(t).Attributes["name"].(rschema.StringAttribute).Validators
	require.NotEmpty(t, vs)
	long127 := string(make([]byte, 0))
	for i := 0; i < 127; i++ {
		long127 += "a"
	}
	for _, ok := range []string{"a", "env-1", "my env", "1a--1-1-a-", long127} {
		assert.False(t, runStringValidators(t, vs, ok), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "[]", "a/b", `a\b`, "a:b", "a|b", "a<b", "a>b", "a+b", "a=b", "a;b", "a?b", "a*b", `a"b`, "a,b", long127 + "a"} {
		assert.True(t, runStringValidators(t, vs, bad), "%q must be rejected", bad)
	}
}

func TestEnvironmentDataSource_ProjectIDAndNameValidation(t *testing.T) {
	sch := dataSourceSchemaOf(t)
	pvs := sch.Attributes["project_id"].(dsschema.StringAttribute).Validators
	require.NotEmpty(t, pvs)
	assert.False(t, runStringValidators(t, pvs, uuid.NewString()))
	assert.True(t, runStringValidators(t, pvs, "not-a-uuid"))

	nvs := sch.Attributes["name"].(dsschema.StringAttribute).Validators
	require.NotEmpty(t, nvs)
	withName := func(v string) tfsdk.Config { return dataSourceConfig(t, sch, nil, &v) }
	assert.False(t, runStringValidators(t, nvs, "env-1", withName("env-1")))
	for _, bad := range []string{"", "   ", "\t\n"} {
		assert.True(t, runStringValidators(t, nvs, bad, withName(bad)), "%q must be rejected", bad)
	}
}

// dataSourceConfig builds a config for the data source with the given lookup keys.
func dataSourceConfig(t *testing.T, sch dsschema.Schema, envID *int64, name *string) tfsdk.Config {
	t.Helper()
	typ := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for k, at := range typ.AttributeTypes {
		vals[k] = tftypes.NewValue(at, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, testEnvProjectID.String())
	if envID != nil {
		vals["environment_id"] = tftypes.NewValue(tftypes.Number, *envID)
	}
	if name != nil {
		vals["name"] = tftypes.NewValue(tftypes.String, *name)
	}
	return tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(typ, vals)}
}

func TestEnvironmentDataSource_LookupKeyValidation(t *testing.T) {
	sch := dataSourceSchemaOf(t)
	one, minusOne := int64(1), int64(-1)
	nm := "env-1"

	cases := []struct {
		label     string
		envID     *int64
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
			cfg := dataSourceConfig(t, sch, tc.envID, tc.name)
			failed := false

			idAttr := sch.Attributes["environment_id"].(dsschema.Int64Attribute)
			idVal := types.Int64Null()
			if tc.envID != nil {
				idVal = types.Int64Value(*tc.envID)
			}
			for _, v := range idAttr.Validators {
				resp := &validator.Int64Response{}
				v.ValidateInt64(context.Background(), validator.Int64Request{
					Path: path.Root("environment_id"), PathExpression: path.MatchRoot("environment_id"),
					Config: cfg, ConfigValue: idVal,
				}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}

			nameAttr := sch.Attributes["name"].(dsschema.StringAttribute)
			nameVal := types.StringNull()
			if tc.name != nil {
				nameVal = types.StringValue(*tc.name)
			}
			for _, v := range nameAttr.Validators {
				resp := &validator.StringResponse{}
				v.ValidateString(context.Background(), validator.StringRequest{
					Path: path.Root("name"), PathExpression: path.MatchRoot("name"),
					Config: cfg, ConfigValue: nameVal,
				}, resp)
				failed = failed || resp.Diagnostics.HasError()
			}
			assert.Equal(t, tc.wantError, failed)
		})
	}
}

func TestEnvironmentDataSource_ReadByIDPopulatesComputedFields(t *testing.T) {
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTaskagentClient(ctrl)
	d := &EnvironmentDataSource{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentByIdArgs) (*taskagent.EnvironmentInstance, error) {
			require.NotNil(t, args.Expands)
			assert.Equal(t, taskagent.EnvironmentExpandsValues.ResourceReferences, *args.Expands)
			return apiEnvironment(), nil
		},
	)

	sch := dataSourceSchemaOf(t)
	id := int64(42)
	req := datasource.ReadRequest{Config: dataSourceConfig(t, sch, &id, nil)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "Creator One", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T06:24:04.2866667Z", got.CreatedOn.ValueString())
	assert.Equal(t, "Editor Two", got.LastModifiedBy.ValueString())
	assert.Len(t, got.Resources.Elements(), 2)
}

func TestEnvironmentDataSource_ReadByNameExpandsResources(t *testing.T) {
	ctrl := gomock.NewController(t)
	m := azdosdkmocks.NewMockTaskagentClient(ctrl)
	d := &EnvironmentDataSource{client: &client.AggregatedClient{TaskAgentClient: m, Ctx: context.Background()}}
	listed := taskagent.EnvironmentInstance{Id: converter.Int(42), Name: converter.String("env-one")}
	m.EXPECT().GetEnvironments(gomock.Any(), gomock.Any()).Return(
		&taskagent.GetEnvironmentsResponseValue{Value: []taskagent.EnvironmentInstance{listed}}, nil,
	)
	m.EXPECT().GetEnvironmentById(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args taskagent.GetEnvironmentByIdArgs) (*taskagent.EnvironmentInstance, error) {
			assert.Equal(t, 42, *args.EnvironmentId)
			require.NotNil(t, args.Expands)
			return apiEnvironment(), nil
		},
	)

	sch := dataSourceSchemaOf(t)
	nm := "env-one"
	req := datasource.ReadRequest{Config: dataSourceConfig(t, sch, nil, &nm)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), req, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got environmentDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, int64(42), got.EnvironmentID.ValueInt64())
	assert.Len(t, got.Resources.Elements(), 2)
}
