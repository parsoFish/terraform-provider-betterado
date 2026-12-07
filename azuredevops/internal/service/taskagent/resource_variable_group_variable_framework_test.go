//go:build all || resource_variable_group_variable_framework

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const variableGroupVariableTestGroupID = 42

func variableGroupVariableSchemaOf(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewVariableGroupVariableResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

func newVariableGroupVariableTestResource(t *testing.T) (*VariableGroupVariableResource, *azdosdkmocks.MockTaskagentClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	taskMock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	return &VariableGroupVariableResource{client: &client.AggregatedClient{
		TaskAgentClient: taskMock,
		Ctx:             context.Background(),
	}}, taskMock
}

func variableGroupVariableStrings(t *testing.T, a schema.Attribute, value string) bool {
	t.Helper()
	sa, ok := a.(schema.StringAttribute)
	require.True(t, ok)
	for _, v := range sa.Validators {
		resp := validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestVariableGroupVariable_Schema_attributeValidators(t *testing.T) {
	sch := variableGroupVariableSchemaOf(t)

	assert.True(t, variableGroupVariableStrings(t, sch.Attributes["project_id"], testVGProjectID))
	assert.False(t, variableGroupVariableStrings(t, sch.Attributes["project_id"], "not-a-uuid"), "project_id must be a UUID")
	assert.False(t, variableGroupVariableStrings(t, sch.Attributes["project_id"], ""), "project_id must not be empty")

	for _, ok := range []string{"1", "42", "123456"} {
		assert.True(t, variableGroupVariableStrings(t, sch.Attributes["variable_group_id"], ok), ok)
	}
	for _, bad := range []string{"", "abc", "4 2", "-1", "1.5", "0"} {
		assert.False(t, variableGroupVariableStrings(t, sch.Attributes["variable_group_id"], bad), "variable_group_id %q must be rejected", bad)
	}

	assert.True(t, variableGroupVariableStrings(t, sch.Attributes["name"], "MY_VAR"))
	assert.False(t, variableGroupVariableStrings(t, sch.Attributes["name"], ""), "name must not be empty")
}

// variableGroupVariableValidateValue runs the value attribute's validators against a
// config holding the given value and secret_value (nil = unset).
func variableGroupVariableValidateValue(t *testing.T, value, secret *string) bool {
	t.Helper()
	ctx := context.Background()
	sch := variableGroupVariableSchemaOf(t)
	str := func(s *string) tftypes.Value {
		if s == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *s)
	}
	raw := tftypes.NewValue(sch.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, nil),
		"project_id":        tftypes.NewValue(tftypes.String, testVGProjectID),
		"variable_group_id": tftypes.NewValue(tftypes.String, "42"),
		"name":              tftypes.NewValue(tftypes.String, "v"),
		"value":             str(value),
		"secret_value":      str(secret),
		"is_read_only":      tftypes.NewValue(tftypes.Bool, nil),
	})
	cfg := tfsdk.Config{Schema: sch, Raw: raw}
	cfgValue := types.StringNull()
	if value != nil {
		cfgValue = types.StringValue(*value)
	}

	valueAttr, ok := sch.Attributes["value"].(schema.StringAttribute)
	require.True(t, ok)
	good := true
	for _, v := range valueAttr.Validators {
		resp := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{
			Config:         cfg,
			ConfigValue:    cfgValue,
			Path:           path.Root("value"),
			PathExpression: path.MatchRoot("value"),
		}, &resp)
		if resp.Diagnostics.HasError() {
			good = false
		}
	}
	return good
}

func TestVariableGroupVariable_Schema_exactlyOneOfValueAndSecretValue(t *testing.T) {
	assert.True(t, variableGroupVariableValidateValue(t, strp("plain"), nil), "value alone is accepted")
	assert.True(t, variableGroupVariableValidateValue(t, strp(""), nil), "an empty value is still a value")
	assert.True(t, variableGroupVariableValidateValue(t, nil, strp("s3cret")), "secret_value alone is accepted")
	assert.False(t, variableGroupVariableValidateValue(t, nil, nil), "neither set is rejected")
	assert.False(t, variableGroupVariableValidateValue(t, strp("plain"), strp("s3cret")), "both set is rejected")
}

func TestVariableGroupVariable_Schema_isReadOnly(t *testing.T) {
	sch := variableGroupVariableSchemaOf(t)
	a, ok := sch.Attributes["is_read_only"].(schema.BoolAttribute)
	require.True(t, ok, "is_read_only")
	assert.True(t, a.Optional && a.Computed)
	assert.NotNil(t, a.Default, "is_read_only defaults to false")
}

func variableGroupVariableGroup(vars map[string]interface{}) *taskagent.VariableGroup {
	id := variableGroupVariableTestGroupID
	return &taskagent.VariableGroup{
		Id:        &id,
		Name:      converter.String("group"),
		Type:      converter.String("Vsts"),
		Variables: &vars,
	}
}

func variableGroupVariablePlan(t *testing.T, sch schema.Schema, m variableGroupVariableModel) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &m).HasError())
	return plan
}

func variableGroupVariableModelOf(name string, value, secret *string, readOnly bool) variableGroupVariableModel {
	m := variableGroupVariableModel{
		ID:              types.StringUnknown(),
		ProjectID:       types.StringValue(testVGProjectID),
		VariableGroupID: types.StringValue("42"),
		Name:            types.StringValue(name),
		Value:           types.StringNull(),
		SecretValue:     types.StringNull(),
		IsReadOnly:      types.BoolValue(readOnly),
	}
	if value != nil {
		m.Value = types.StringValue(*value)
	}
	if secret != nil {
		m.SecretValue = types.StringValue(*secret)
	}
	return m
}

func TestVariableGroupVariable_Create_sendsIsReadOnly(t *testing.T) {
	ctx := context.Background()
	r, taskMock := newVariableGroupVariableTestResource(t)
	sch := variableGroupVariableSchemaOf(t)

	existing := variableGroupVariableGroup(map[string]interface{}{
		"other": map[string]interface{}{"value": "kept", "isSecret": false, "isReadOnly": true},
	})
	var sent *taskagent.VariableGroupParameters
	// The GET issued after the write is not expected: the state is built from the
	// plan, so a stale read cannot change it (gomock fails a second GetVariableGroup).
	gomock.InOrder(
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(existing, nil),
		taskMock.EXPECT().UpdateVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.UpdateVariableGroupArgs) (*taskagent.VariableGroup, error) {
				sent = args.VariableGroupParameters
				return existing, nil
			},
		),
	)

	plan := variableGroupVariablePlan(t, sch, variableGroupVariableModelOf("locked", strp("fixed"), nil, true))
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	vars := *sent.Variables
	assert.Equal(t, map[string]any{"value": "fixed", "isSecret": false, "isReadOnly": true}, vars["locked"])
	assert.Equal(t, map[string]interface{}{"value": "kept", "isSecret": false, "isReadOnly": true}, vars["other"], "siblings are untouched")

	var got variableGroupVariableModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, testVGProjectID+"/42/locked", got.ID.ValueString())
	assert.True(t, got.IsReadOnly.ValueBool())
	assert.Equal(t, "fixed", got.Value.ValueString())
}

func TestVariableGroupVariable_Update_changesIsReadOnlyAndKeepsIt(t *testing.T) {
	ctx := context.Background()
	r, taskMock := newVariableGroupVariableTestResource(t)
	sch := variableGroupVariableSchemaOf(t)

	// The service still serves the variable as it was before the write.
	stale := variableGroupVariableGroup(map[string]interface{}{
		"locked": map[string]interface{}{"value": "old", "isSecret": false, "isReadOnly": false},
	})
	var sent *taskagent.VariableGroupParameters
	gomock.InOrder(
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(stale, nil),
		taskMock.EXPECT().UpdateVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.UpdateVariableGroupArgs) (*taskagent.VariableGroup, error) {
				sent = args.VariableGroupParameters
				return stale, nil
			},
		),
	)

	prior := variableGroupVariableModelOf("locked", strp("old"), nil, false)
	prior.ID = types.StringValue(testVGProjectID + "/42/locked")
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &prior).HasError())

	planned := variableGroupVariableModelOf("locked", strp("new"), nil, true)
	planned.ID = prior.ID
	plan := variableGroupVariablePlan(t, sch, planned)

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, map[string]any{"value": "new", "isSecret": false, "isReadOnly": true}, (*sent.Variables)["locked"])

	var got variableGroupVariableModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.True(t, got.IsReadOnly.ValueBool(), "state holds the planned is_read_only, not the stale read")
	assert.Equal(t, "new", got.Value.ValueString())
}

func TestVariableGroupVariable_Create_secretIsSentAsSecret(t *testing.T) {
	ctx := context.Background()
	r, taskMock := newVariableGroupVariableTestResource(t)
	sch := variableGroupVariableSchemaOf(t)

	existing := variableGroupVariableGroup(map[string]interface{}{})
	var sent *taskagent.VariableGroupParameters
	gomock.InOrder(
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(existing, nil),
		taskMock.EXPECT().UpdateVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.UpdateVariableGroupArgs) (*taskagent.VariableGroup, error) {
				sent = args.VariableGroupParameters
				return existing, nil
			},
		),
	)

	plan := variableGroupVariablePlan(t, sch, variableGroupVariableModelOf("token", nil, strp("s3cret"), false))
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, map[string]any{"value": "s3cret", "isSecret": true, "isReadOnly": false}, (*sent.Variables)["token"])
}

func TestVariableGroupVariable_Read_populatesIsReadOnly(t *testing.T) {
	ctx := context.Background()
	sch := variableGroupVariableSchemaOf(t)

	for _, tc := range []struct {
		name     string
		entry    map[string]interface{}
		readOnly bool
	}{
		{"read only", map[string]interface{}{"value": "v", "isSecret": false, "isReadOnly": true}, true},
		{"not read only", map[string]interface{}{"value": "v", "isSecret": false, "isReadOnly": false}, false},
		{"absent means false", map[string]interface{}{"value": "v"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, taskMock := newVariableGroupVariableTestResource(t)
			taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).
				Return(variableGroupVariableGroup(map[string]interface{}{"locked": tc.entry}), nil)

			prior := variableGroupVariableModelOf("locked", strp("v"), nil, !tc.readOnly)
			prior.ID = types.StringValue(testVGProjectID + "/42/locked")
			state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
			require.False(t, state.Set(ctx, &prior).HasError())

			resp := resource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got variableGroupVariableModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, tc.readOnly, got.IsReadOnly.ValueBool())
			assert.Equal(t, "v", got.Value.ValueString())
		})
	}
}

func TestVariableGroupVariable_Read_importedStateGetsIsReadOnly(t *testing.T) {
	ctx := context.Background()
	r, taskMock := newVariableGroupVariableTestResource(t)
	sch := variableGroupVariableSchemaOf(t)
	taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(variableGroupVariableGroup(map[string]interface{}{
		"locked": map[string]interface{}{"value": "v", "isSecret": false, "isReadOnly": true},
	}), nil)

	// ImportState leaves is_read_only null (as does a state written before the attribute existed).
	imported := variableGroupVariableModelOf("locked", nil, nil, false)
	imported.ID = types.StringValue(testVGProjectID + "/42/locked")
	imported.IsReadOnly = types.BoolNull()
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &imported).HasError())

	resp := resource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got variableGroupVariableModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.True(t, got.IsReadOnly.ValueBool())
	assert.False(t, got.IsReadOnly.IsNull())
}
