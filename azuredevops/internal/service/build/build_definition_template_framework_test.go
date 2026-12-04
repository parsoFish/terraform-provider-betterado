//go:build all || build

package build

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const build03TemplateBody = `{"variables":{"system.debug":{"value":"false","allowOverride":true}},"tags":[],"process":{"type":1}}`

func build03TemplateMissing() error {
	return build03Err(500, "DefinitionTemplateNotFoundException", "Pipeline template x was not found.")
}

// build03ServedTemplate is a template as the service returns it: with defaults the configuration did not set.
func build03ServedTemplate(id, name string) *build.BuildDefinitionTemplate {
	body := build.BuildDefinition{}
	if err := json.Unmarshal([]byte(build03TemplateBody), &body); err != nil {
		panic(err)
	}
	queue := "Azure Pipelines"
	body.Url = converter.String("https://dev.azure.com/org/_apis/build/Definitions/0")
	return &build.BuildDefinitionTemplate{
		Id: &id, Name: &name, CanDelete: converter.Bool(true), Category: converter.String("Custom"),
		DefaultHostedQueue: &queue, Template: &body,
	}
}

func build03TemplatePlan(id, name string) buildDefinitionTemplateModel {
	return buildDefinitionTemplateModel{
		ID: types.StringValue(id), ProjectID: types.StringValue("proj"), Name: types.StringValue(name),
		Description: types.StringValue(""), Category: types.StringUnknown(), DefaultHostedQueue: types.StringUnknown(),
		IconTaskID: types.StringUnknown(), Icons: types.MapUnknown(types.StringType), CanDelete: types.BoolUnknown(),
		Template: types.StringValue(build03TemplateBody),
	}
}

func TestBuildDefinitionTemplateResource_Schema(t *testing.T) {
	s := build03ResourceSchema(t, NewBuildDefinitionTemplateResource())
	for _, n := range []string{"project_id", "name", "template"} {
		assert.True(t, s.Attributes[n].IsRequired(), n)
	}
	for _, n := range []string{"id", "description", "category", "default_hosted_queue", "icon_task_id"} {
		assert.True(t, s.Attributes[n].IsOptional(), n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
	}
	assert.True(t, s.Attributes["can_delete"].IsComputed())
	assert.True(t, s.Attributes["icons"].IsComputed())
}

func TestBuildDefinitionTemplateBodyValidator(t *testing.T) {
	v := buildDefinitionTemplateBodyValidator{}
	check := func(value types.String) bool {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.False(t, check(types.StringValue(build03TemplateBody)))
	assert.False(t, check(types.StringUnknown()))
	assert.True(t, check(types.StringValue(`[1]`)), "not an object")
	assert.True(t, check(types.StringValue(`{"nope":1}`)), "a key a build definition does not have")
	assert.True(t, check(types.StringValue(`{`)), "not JSON")
	assert.True(t, check(types.StringValue(`{} {}`)), "data after the object")
}

func TestBuildDefinitionTemplateJSONSubset(t *testing.T) {
	parse := func(s string) any {
		var v any
		require.NoError(t, json.Unmarshal([]byte(s), &v))
		return v
	}
	got := parse(`{"a":1,"b":{"c":[{"d":1,"e":2}],"f":"x"},"g":null,"extra":true}`)
	cases := []struct {
		want string
		ok   bool
	}{
		{`{"a":1}`, true},
		{`{"b":{"c":[{"d":1}]}}`, true},
		{`{"a":2}`, false},
		{`{"b":{"c":[{"d":1},{"d":2}]}}`, false},
		{`{"missing":"value"}`, false},
		{`{"missing":[]}`, true},
		{`{"missing":{}}`, true},
		{`{"missing":null}`, true},
		{`{"g":null}`, true},
	}
	for _, c := range cases {
		assert.Equal(t, c.ok, buildDefinitionTemplateJSONSubset(parse(c.want), got), c.want)
	}
}

func TestBuildDefinitionTemplateBody_KeepsTheConfiguredValueUnlessItDrifted(t *testing.T) {
	served := build03ServedTemplate("t1", "n")
	configured := types.StringValue(build03TemplateBody)

	kept, err := buildDefinitionTemplateBody(configured, served)
	require.NoError(t, err)
	assert.Equal(t, build03TemplateBody, kept.ValueString(), "defaults the service fills in are not drift")

	drifted := build03ServedTemplate("t1", "n")
	drifted.Template.Variables = &map[string]build.BuildDefinitionVariable{"system.debug": {Value: converter.String("true")}}
	got, err := buildDefinitionTemplateBody(configured, drifted)
	require.NoError(t, err)
	assert.NotEqual(t, build03TemplateBody, got.ValueString())
	assert.Contains(t, got.ValueString(), `"value":"true"`)

	imported, err := buildDefinitionTemplateBody(types.StringNull(), served)
	require.NoError(t, err)
	assert.Contains(t, imported.ValueString(), `"process"`)
}

func build03TemplateCreate(t *testing.T, env build03Env, plan buildDefinitionTemplateModel) (*resource.CreateResponse, buildDefinitionTemplateModel) {
	t.Helper()
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	resp := &resource.CreateResponse{State: build03EmptyState(s)}
	r.Create(context.Background(), resource.CreateRequest{Plan: build03Plan(t, s, &plan)}, resp)
	var out buildDefinitionTemplateModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func TestBuildDefinitionTemplateResource_CreateSavesUnderTheChosenIDAndKeepsTheConfiguredBody(t *testing.T) {
	env := build03NewEnv(t)
	gomock.InOrder(
		env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03TemplateMissing()),
		env.mock.EXPECT().SaveTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.SaveTemplateArgs) (*build.BuildDefinitionTemplate, error) {
				assert.Equal(t, "proj", *args.Project)
				assert.Equal(t, "my-template", *args.TemplateId)
				assert.Equal(t, "my-template", *args.Template.Id)
				assert.Equal(t, "My template", *args.Template.Name)
				require.NotNil(t, args.Template.Template)
				assert.Nil(t, args.Template.Category, "an unset category is left to the service")
				return build03ServedTemplate("my-template", "My template"), nil
			},
		),
		env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("my-template", "My template"), nil),
	)

	resp, got := build03TemplateCreate(t, env, build03TemplatePlan("my-template", "My template"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "my-template", got.ID.ValueString())
	assert.Equal(t, "Custom", got.Category.ValueString(), "computed values come from the write's response")
	assert.True(t, got.CanDelete.ValueBool())
	assert.Equal(t, build03TemplateBody, got.Template.ValueString())
}

func TestBuildDefinitionTemplateResource_CreateGeneratesAnIDWhenNoneIsGiven(t *testing.T) {
	env := build03NewEnv(t)
	plan := build03TemplatePlan("", "n")
	plan.ID = types.StringUnknown()
	var saved string
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03TemplateMissing())
	env.mock.EXPECT().SaveTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.SaveTemplateArgs) (*build.BuildDefinitionTemplate, error) {
			saved = *args.TemplateId
			return build03ServedTemplate(saved, "n"), nil
		},
	)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("any", "n"), nil)

	resp, got := build03TemplateCreate(t, env, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	_, err := uuid.Parse(saved)
	assert.NoError(t, err, "the generated ID is a UUID")
	assert.Equal(t, saved, got.ID.ValueString())
}

func TestBuildDefinitionTemplateResource_CreateNeverOverwritesAnExistingTemplate(t *testing.T) {
	env := build03NewEnv(t) // SaveTemplate is not expected: a call fails the test
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("blank", "Empty pipeline"), nil)

	resp, _ := build03TemplateCreate(t, env, build03TemplatePlan("blank", "mine"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build definition template already exists", resp.Diagnostics.Errors()[0].Summary())
}

func TestBuildDefinitionTemplateResource_CreateReturnsAPIErrors(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03Err(503, "Unavailable", "try later"))

	resp, _ := build03TemplateCreate(t, env, build03TemplatePlan("t", "n"))
	require.True(t, resp.Diagnostics.HasError(), "a failed existence check is not 'does not exist'")
}

func TestBuildDefinitionTemplateResource_ReadOfAMissingTemplateRemovesIt(t *testing.T) {
	env := build03NewEnv(t)
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03TemplatePlan("t", "n")

	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03TemplateMissing())
	resp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.State.Raw.IsNull())

	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03Err(503, "Unavailable", "try later"))
	errResp := &resource.ReadResponse{State: build03State(t, s, &state)}
	r.Read(context.Background(), resource.ReadRequest{State: build03State(t, s, &state)}, errResp)
	require.True(t, errResp.Diagnostics.HasError())
	assert.False(t, errResp.State.Raw.IsNull())
}

func TestBuildDefinitionTemplateResource_UpdateSavesTheNewNameUnderTheSameID(t *testing.T) {
	env := build03NewEnv(t)
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03TemplatePlan("t1", "old")
	plan := build03TemplatePlan("t1", "renamed")
	env.mock.EXPECT().SaveTemplate(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.SaveTemplateArgs) (*build.BuildDefinitionTemplate, error) {
			assert.Equal(t, "t1", *args.TemplateId)
			return build03ServedTemplate("t1", "renamed"), nil
		},
	)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "renamed"), nil)

	resp := &resource.UpdateResponse{State: build03EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build03Plan(t, s, &plan), State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got buildDefinitionTemplateModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed", got.Name.ValueString(), "the name comes from the write's response")
}

func TestBuildDefinitionTemplateResource_DeleteToleratesAMissingTemplate(t *testing.T) {
	env := build03NewEnv(t)
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03TemplatePlan("t1", "n")

	env.mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(build03TemplateMissing())
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	env.mock.EXPECT().DeleteTemplate(gomock.Any(), gomock.Any()).Return(build03Err(503, "Unavailable", "try later"))
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: build03State(t, s, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
}

// ── data source ──────────────────────────────────────────────────────────────

func build03TemplateDSRead(t *testing.T, env build03Env, cfg buildDefinitionTemplateModel) (*datasource.ReadResponse, buildDefinitionTemplateModel) {
	t.Helper()
	d := &BuildDefinitionTemplateDataSource{client: env.client}
	s := build03DataSourceSchema(t, d)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	d.Read(context.Background(), datasource.ReadRequest{Config: build03DataSourceConfig(t, s, &cfg)}, resp)
	var out buildDefinitionTemplateModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &out).HasError())
	}
	return resp, out
}

func build03TemplateDSConfig(id, name types.String) buildDefinitionTemplateModel {
	return buildDefinitionTemplateModel{
		ID: id, ProjectID: types.StringValue("proj"), Name: name, Description: types.StringNull(), Category: types.StringNull(),
		DefaultHostedQueue: types.StringNull(), IconTaskID: types.StringNull(), Icons: types.MapNull(types.StringType),
		CanDelete: types.BoolNull(), Template: types.StringNull(),
	}
}

func TestBuildDefinitionTemplateDataSource_ByID(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("blank", "Empty pipeline"), nil)

	resp, got := build03TemplateDSRead(t, env, build03TemplateDSConfig(types.StringValue("blank"), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "Empty pipeline", got.Name.ValueString())
	assert.Equal(t, "Custom", got.Category.ValueString())
	assert.Contains(t, got.Template.ValueString(), `"process"`)
}

func TestBuildDefinitionTemplateDataSource_ByName(t *testing.T) {
	env := build03NewEnv(t)
	list := []build.BuildDefinitionTemplate{*build03ServedTemplate("a", "Alpha"), *build03ServedTemplate("b", "Beta")}
	env.mock.EXPECT().GetTemplates(gomock.Any(), gomock.Any()).Return(&list, nil)

	resp, got := build03TemplateDSRead(t, env, build03TemplateDSConfig(types.StringNull(), types.StringValue("Beta")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "b", got.ID.ValueString())
}

func TestBuildDefinitionTemplateDataSource_NameThatMatchesNothingOrSeveralIsAnError(t *testing.T) {
	env := build03NewEnv(t)
	list := []build.BuildDefinitionTemplate{*build03ServedTemplate("a", "Same"), *build03ServedTemplate("b", "Same")}
	env.mock.EXPECT().GetTemplates(gomock.Any(), gomock.Any()).Return(&list, nil).Times(2)

	resp, _ := build03TemplateDSRead(t, env, build03TemplateDSConfig(types.StringNull(), types.StringValue("Nope")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build definition template not found", resp.Diagnostics.Errors()[0].Summary())

	resp, _ = build03TemplateDSRead(t, env, build03TemplateDSConfig(types.StringNull(), types.StringValue("Same")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build definition template name is ambiguous", resp.Diagnostics.Errors()[0].Summary())
}

func TestBuildDefinitionTemplateDataSource_UnknownIDIsAnError(t *testing.T) {
	env := build03NewEnv(t)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03TemplateMissing())

	resp, _ := build03TemplateDSRead(t, env, build03TemplateDSConfig(types.StringValue("nope"), types.StringNull()))
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Build definition template not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestBuildDefinitionTemplateResource_UpdateWaitsUntilTheRenameIsServed(t *testing.T) {
	interval, timeout := buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout
	buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout = time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout = interval, timeout })

	env := build03NewEnv(t)
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03TemplatePlan("t1", "old")
	plan := build03TemplatePlan("t1", "renamed")
	env.mock.EXPECT().SaveTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "renamed"), nil)
	// The reads that follow the write: not served at all, then the old name, then the new one.
	gomock.InOrder(
		env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(nil, build03TemplateMissing()),
		env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "old"), nil),
		env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "renamed"), nil),
	)

	resp := &resource.UpdateResponse{State: build03EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build03Plan(t, s, &plan), State: build03State(t, s, &state)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestBuildDefinitionTemplateResource_UpdateTimesOutWhenTheRenameIsNeverServed(t *testing.T) {
	interval, timeout := buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout
	buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout = time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { buildDefinitionTemplatePollInterval, buildDefinitionTemplatePollTimeout = interval, timeout })

	env := build03NewEnv(t)
	r := &BuildDefinitionTemplateResource{client: env.client}
	s := build03ResourceSchema(t, r)
	state := build03TemplatePlan("t1", "old")
	plan := build03TemplatePlan("t1", "renamed")
	env.mock.EXPECT().SaveTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "renamed"), nil)
	env.mock.EXPECT().GetTemplate(gomock.Any(), gomock.Any()).Return(build03ServedTemplate("t1", "old"), nil).AnyTimes()

	resp := &resource.UpdateResponse{State: build03EmptyState(s)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: build03Plan(t, s, &plan), State: build03State(t, s, &state)}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show the saved values")
}
