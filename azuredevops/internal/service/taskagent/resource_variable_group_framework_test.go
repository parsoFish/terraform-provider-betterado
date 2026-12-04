//go:build all || resource_variable_group_framework

package taskagent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	testVGProjectID  = "11111111-1111-1111-1111-111111111111"
	testVGOtherID    = "22222222-2222-2222-2222-222222222222"
	testVGEndpointID = "33333333-3333-3333-3333-333333333333"
)

func variableGroupSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewVariableGroupResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	return resp.Schema
}

// objectOf builds an object value of the given type with every attribute null
// except those in set.
func objectOf(t *testing.T, typ tftypes.Type, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for name, v := range set {
		require.Contains(t, obj.AttributeTypes, name)
		vals[name] = v
	}
	return tftypes.NewValue(obj, vals)
}

// variableConfig describes one variable of a config under test; nil = unset.
type variableConfig struct {
	name                       string
	value, secretValue         *string
	isSecret, isReadOnly       *bool
	valueUnknown, secretUnknwn bool
}

func strp(s string) *string { return &s }
func boolp(b bool) *bool    { return &b }

// validateVariableGroupConfig runs ValidateConfig against a config holding the
// given variables and, when withKeyVault, one key_vault block.
func validateVariableGroupConfig(t *testing.T, withKeyVault, keyVaultUnknown bool, vars ...variableConfig) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	sch := variableGroupSchema(t)
	typ, ok := sch.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	varList, ok := typ.AttributeTypes["variable"].(tftypes.List)
	require.True(t, ok)
	varElems := make([]tftypes.Value, 0, len(vars))
	for _, v := range vars {
		set := map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, v.name)}
		if v.value != nil {
			set["value"] = tftypes.NewValue(tftypes.String, *v.value)
		}
		if v.valueUnknown {
			set["value"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		}
		if v.secretValue != nil {
			set["secret_value"] = tftypes.NewValue(tftypes.String, *v.secretValue)
		}
		if v.secretUnknwn {
			set["secret_value"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		}
		if v.isSecret != nil {
			set["is_secret"] = tftypes.NewValue(tftypes.Bool, *v.isSecret)
		}
		if v.isReadOnly != nil {
			set["is_read_only"] = tftypes.NewValue(tftypes.Bool, *v.isReadOnly)
		}
		varElems = append(varElems, objectOf(t, varList.ElementType, set))
	}

	kvList, ok := typ.AttributeTypes["key_vault"].(tftypes.List)
	require.True(t, ok)
	kvValue := tftypes.NewValue(kvList, nil)
	switch {
	case keyVaultUnknown:
		kvValue = tftypes.NewValue(kvList, tftypes.UnknownValue)
	case withKeyVault:
		kvValue = tftypes.NewValue(kvList, []tftypes.Value{objectOf(t, kvList.ElementType, map[string]tftypes.Value{
			"name":                tftypes.NewValue(tftypes.String, "vault"),
			"service_endpoint_id": tftypes.NewValue(tftypes.String, testVGEndpointID),
		})})
	}

	raw := objectOf(t, typ, map[string]tftypes.Value{
		"project_id": tftypes.NewValue(tftypes.String, testVGProjectID),
		"name":       tftypes.NewValue(tftypes.String, "group"),
		"variable":   tftypes.NewValue(varList, varElems),
		"key_vault":  kvValue,
	})

	r, ok := NewVariableGroupResource().(*VariableGroupResource)
	require.True(t, ok)
	resp := resource.ValidateConfigResponse{}
	r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sch, Raw: raw}}, &resp)
	return resp.Diagnostics
}

func TestVariableGroupResource_ValidateConfig_plainVariables(t *testing.T) {
	cases := []struct {
		name    string
		vars    []variableConfig
		wantErr bool
	}{
		{"name only", []variableConfig{{name: "a"}}, false},
		{"value only", []variableConfig{{name: "a", value: strp("v")}}, false},
		{"secret with value", []variableConfig{{name: "a", isSecret: boolp(true), secretValue: strp("s")}}, false},
		{"value with is_secret false", []variableConfig{{name: "a", value: strp("v"), isSecret: boolp(false)}}, false},
		{"read only value", []variableConfig{{name: "a", value: strp("v"), isReadOnly: boolp(true)}}, false},
		{"value and secret_value", []variableConfig{{name: "a", value: strp("v"), secretValue: strp("s")}}, true},
		{"value and is_secret", []variableConfig{{name: "a", value: strp("v"), isSecret: boolp(true)}}, true},
		{"secret_value without is_secret", []variableConfig{{name: "a", secretValue: strp("s")}}, true},
		{"secret_value with is_secret false", []variableConfig{{name: "a", secretValue: strp("s"), isSecret: boolp(false)}}, true},
		{"is_secret without secret_value", []variableConfig{{name: "a", isSecret: boolp(true)}}, true},
		{"unknown value is not judged", []variableConfig{{name: "a", valueUnknown: true, secretValue: strp("s")}}, false},
		{"one bad variable among good ones", []variableConfig{{name: "a", value: strp("v")}, {name: "b", value: strp("v"), isSecret: boolp(true)}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateVariableGroupConfig(t, false, false, tc.vars...)
			assert.Equal(t, tc.wantErr, diags.HasError(), "diagnostics: %v", diags)
		})
	}
}

func TestVariableGroupResource_ValidateConfig_keyVaultVariables(t *testing.T) {
	cases := []struct {
		name    string
		vars    []variableConfig
		wantErr bool
	}{
		{"names only", []variableConfig{{name: "a"}, {name: "b"}}, false},
		{"value", []variableConfig{{name: "a", value: strp("v")}}, true},
		{"secret_value", []variableConfig{{name: "a", secretValue: strp("s")}}, true},
		{"is_secret", []variableConfig{{name: "a", isSecret: boolp(false)}}, true},
		{"is_read_only", []variableConfig{{name: "a", isReadOnly: boolp(true)}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := validateVariableGroupConfig(t, true, false, tc.vars...)
			assert.Equal(t, tc.wantErr, diags.HasError(), "diagnostics: %v", diags)
		})
	}

	t.Run("key_vault not yet known skips the check", func(t *testing.T) {
		diags := validateVariableGroupConfig(t, false, true, variableConfig{name: "a", value: strp("v"), isSecret: boolp(true)})
		assert.False(t, diags.HasError(), "diagnostics: %v", diags)
	})
}

func variableGroupRunStringValidators(vs []validator.String, value string) diag.Diagnostics {
	var diags diag.Diagnostics
	for _, v := range vs {
		resp := validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
		diags.Append(resp.Diagnostics...)
	}
	return diags
}

func runListValidators(t *testing.T, vs []validator.List, n int) diag.Diagnostics {
	t.Helper()
	elems := make([]attr.Value, 0, n)
	for i := 0; i < n; i++ {
		elems = append(elems, types.StringValue("x"))
	}
	list, d := types.ListValue(types.StringType, elems)
	require.False(t, d.HasError())
	var diags diag.Diagnostics
	for _, v := range vs {
		resp := validator.ListResponse{}
		v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: list}, &resp)
		diags.Append(resp.Diagnostics...)
	}
	return diags
}

func TestVariableGroupResource_Schema_validators(t *testing.T) {
	sch := variableGroupSchema(t)

	projectID, ok := sch.Attributes["project_id"].(schema.StringAttribute)
	require.True(t, ok)
	assert.False(t, variableGroupRunStringValidators(projectID.Validators, testVGProjectID).HasError())
	assert.True(t, variableGroupRunStringValidators(projectID.Validators, "not-a-uuid").HasError(), "project_id must be a UUID")

	name, ok := sch.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	assert.False(t, variableGroupRunStringValidators(name.Validators, "group").HasError())
	assert.True(t, variableGroupRunStringValidators(name.Validators, "   ").HasError(), "name must not be blank")
	assert.True(t, variableGroupRunStringValidators(name.Validators, "").HasError(), "name must not be empty")

	variable, ok := sch.Blocks["variable"].(schema.ListNestedBlock)
	require.True(t, ok, "variable is a block")
	assert.True(t, runListValidators(t, variable.Validators, 0).HasError(), "variable needs at least one element")
	assert.False(t, runListValidators(t, variable.Validators, 1).HasError())
	var noBlock diag.Diagnostics
	for _, v := range variable.Validators {
		resp := validator.ListResponse{}
		v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: types.ListNull(types.StringType)}, &resp)
		noBlock.Append(resp.Diagnostics...)
	}
	assert.True(t, noBlock.HasError(), "a group without any variable block is rejected")

	keyVault, ok := sch.Attributes["key_vault"].(schema.ListNestedAttribute)
	require.True(t, ok)
	assert.False(t, runListValidators(t, keyVault.Validators, 1).HasError())
	assert.True(t, runListValidators(t, keyVault.Validators, 2).HasError(), "key_vault takes at most one block")

	kvName, ok := keyVault.NestedObject.Attributes["name"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, variableGroupRunStringValidators(kvName.Validators, " \t").HasError(), "key_vault.name must not be blank")
	assert.False(t, variableGroupRunStringValidators(kvName.Validators, "vault").HasError())

	kvEndpoint, ok := keyVault.NestedObject.Attributes["service_endpoint_id"].(schema.StringAttribute)
	require.True(t, ok)
	assert.True(t, variableGroupRunStringValidators(kvEndpoint.Validators, "nope").HasError(), "service_endpoint_id must be a UUID")
	assert.False(t, variableGroupRunStringValidators(kvEndpoint.Validators, testVGEndpointID).HasError())
}

func TestVariableGroupResource_Schema_computedAttributes(t *testing.T) {
	sch := variableGroupSchema(t)
	for _, name := range []string{"type", "is_shared", "created_by", "created_on", "modified_by", "modified_on"} {
		a, ok := sch.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
		assert.False(t, a.IsRequired(), name)
	}

	variable, ok := sch.Blocks["variable"].(schema.ListNestedBlock)
	require.True(t, ok, "variable is a block")
	readOnly, ok := variable.NestedObject.Attributes["is_read_only"].(schema.BoolAttribute)
	require.True(t, ok, "variable.is_read_only")
	assert.True(t, readOnly.Optional && readOnly.Computed)

	keyVault, ok := sch.Attributes["key_vault"].(schema.ListNestedAttribute)
	require.True(t, ok)
	refreshed, ok := keyVault.NestedObject.Attributes["last_refreshed_on"].(schema.StringAttribute)
	require.True(t, ok, "key_vault.last_refreshed_on")
	assert.True(t, refreshed.Computed && !refreshed.Optional)
}

func TestVariableGroupTypePlanModifier(t *testing.T) {
	ctx := context.Background()
	sch := variableGroupSchema(t)
	typ, ok := sch.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	kvList, ok := typ.AttributeTypes["key_vault"].(tftypes.List)
	require.True(t, ok)

	plan := func(kv tftypes.Value) tfsdk.Plan {
		return tfsdk.Plan{Schema: sch, Raw: objectOf(t, typ, map[string]tftypes.Value{"key_vault": kv})}
	}
	run := func(kv tftypes.Value) types.String {
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		variableGroupTypePlanModifier{}.PlanModifyString(ctx, planmodifier.StringRequest{Plan: plan(kv), PlanValue: types.StringUnknown()}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return resp.PlanValue
	}

	oneBlock := tftypes.NewValue(kvList, []tftypes.Value{objectOf(t, kvList.ElementType, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "vault"),
	})})
	assert.Equal(t, "AzureKeyVault", run(oneBlock).ValueString())
	assert.Equal(t, "Vsts", run(tftypes.NewValue(kvList, nil)).ValueString())
	assert.Equal(t, "Vsts", run(tftypes.NewValue(kvList, []tftypes.Value{})).ValueString())
	assert.True(t, run(tftypes.NewValue(kvList, tftypes.UnknownValue)).IsUnknown(), "an unknown key_vault leaves type unknown")
}

func TestMergeProjectReferences(t *testing.T) {
	owner := uuid.MustParse(testVGProjectID)
	other := uuid.MustParse(testVGOtherID)
	ref := func(id uuid.UUID, name, desc string) taskagent.VariableGroupProjectReference {
		return taskagent.VariableGroupProjectReference{
			Name:             converter.String(name),
			Description:      converter.String(desc),
			ProjectReference: &taskagent.ProjectReference{Id: &id},
		}
	}

	t.Run("no existing references yields only the owner", func(t *testing.T) {
		got := *mergeProjectReferences(nil, owner, "n", "d")
		require.Len(t, got, 1)
		assert.Equal(t, owner, *got[0].ProjectReference.Id)
		assert.Equal(t, "n", *got[0].Name)
		assert.Equal(t, "d", *got[0].Description)
	})

	t.Run("other projects are kept and the owner is renamed", func(t *testing.T) {
		got := *mergeProjectReferences([]taskagent.VariableGroupProjectReference{
			ref(owner, "old", "old desc"),
			ref(other, "shared", "shared desc"),
		}, owner, "new", "new desc")
		require.Len(t, got, 2)
		assert.Equal(t, owner, *got[0].ProjectReference.Id)
		assert.Equal(t, "new", *got[0].Name)
		assert.Equal(t, "new desc", *got[0].Description)
		assert.Equal(t, other, *got[1].ProjectReference.Id)
		assert.Equal(t, "shared", *got[1].Name, "a reference to another project passes through unchanged")
	})

	t.Run("an owner missing from the service answer is added", func(t *testing.T) {
		got := *mergeProjectReferences([]taskagent.VariableGroupProjectReference{ref(other, "shared", "d")}, owner, "n", "d")
		require.Len(t, got, 2)
		assert.Equal(t, other, *got[0].ProjectReference.Id)
		assert.Equal(t, owner, *got[1].ProjectReference.Id)
	})

	t.Run("references without a project are passed through", func(t *testing.T) {
		got := *mergeProjectReferences([]taskagent.VariableGroupProjectReference{{Name: converter.String("odd")}}, owner, "n", "d")
		require.Len(t, got, 2)
		assert.Equal(t, "odd", *got[0].Name)
	})
}

func variableListOf(t *testing.T, vars ...variableModel) types.List {
	t.Helper()
	objs := make([]attr.Value, 0, len(vars))
	for _, v := range vars {
		o, d := types.ObjectValueFrom(context.Background(), variableAttrTypes, v)
		require.False(t, d.HasError(), "%v", d)
		objs = append(objs, o)
	}
	l, d := types.ListValue(types.ObjectType{AttrTypes: variableAttrTypes}, objs)
	require.False(t, d.HasError(), "%v", d)
	return l
}

func plainVariable(name, value string, readOnly bool) variableModel {
	return variableModel{
		Name:        types.StringValue(name),
		Value:       types.StringValue(value),
		SecretValue: types.StringValue(""),
		IsSecret:    types.BoolValue(false),
		IsReadOnly:  types.BoolValue(readOnly),
		ContentType: types.StringValue(""),
		Enabled:     types.BoolValue(false),
		Expires:     types.StringValue(""),
	}
}

func TestVariableGroupResource_expandToParams(t *testing.T) {
	r := &VariableGroupResource{}
	secret := plainVariable("token", "", false)
	secret.IsSecret = types.BoolValue(true)
	secret.SecretValue = types.StringValue("s3cret")
	plan := &variableGroupModel{
		ProjectID:   types.StringValue(testVGProjectID),
		Name:        types.StringValue("grp"),
		Description: types.StringValue("desc"),
		Variable:    variableListOf(t, plainVariable("ro", "1", true), plainVariable("rw", "2", false), secret),
		KeyVault:    types.ListNull(types.ObjectType{AttrTypes: keyVaultAttrTypes}),
	}

	params, diags := r.expandToParams(context.Background(), plan, nil)
	require.False(t, diags.HasError(), "%v", diags)
	vars := *params.Variables

	ro, ok := vars["ro"].(taskagent.VariableValue)
	require.True(t, ok)
	assert.True(t, *ro.IsReadOnly)
	assert.Equal(t, "1", *ro.Value)

	rw, ok := vars["rw"].(taskagent.VariableValue)
	require.True(t, ok)
	assert.False(t, *rw.IsReadOnly)

	tok, ok := vars["token"].(taskagent.VariableValue)
	require.True(t, ok)
	assert.True(t, *tok.IsSecret)
	assert.Equal(t, "s3cret", *tok.Value)

	require.Len(t, *params.VariableGroupProjectReferences, 1)
}

func TestFlattenVariableGroup_metadataAndReadOnly(t *testing.T) {
	r := &VariableGroupResource{}
	id := 7
	created := time.Date(2026, 12, 4, 6, 14, 18, 906666700, time.UTC)
	modified := created.Add(time.Hour)
	vg := &taskagent.VariableGroup{
		Id:          &id,
		Name:        converter.String("grp"),
		Description: converter.String("desc"),
		IsShared:    converter.Bool(true),
		CreatedBy:   &webapi.IdentityRef{DisplayName: converter.String("Creator")},
		CreatedOn:   &azuredevops.Time{Time: created},
		ModifiedBy:  &webapi.IdentityRef{DisplayName: converter.String("Modifier")},
		ModifiedOn:  &azuredevops.Time{Time: modified},
		Variables: &map[string]interface{}{
			"ro": map[string]interface{}{"value": "1", "isReadOnly": true},
			"rw": map[string]interface{}{"value": "2"},
		},
	}

	model, diags := r.flattenToModel(context.Background(), vg, testVGProjectID, nil)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "Vsts", model.Type.ValueString(), "a group without a type is Vsts")
	assert.True(t, model.IsShared.ValueBool())
	assert.Equal(t, "Creator", model.CreatedBy.ValueString())
	assert.Equal(t, "Modifier", model.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T06:14:18.9066667Z", model.CreatedOn.ValueString())
	assert.Equal(t, "2026-12-04T07:14:18.9066667Z", model.ModifiedOn.ValueString())

	var vars []variableModel
	require.False(t, model.Variable.ElementsAs(context.Background(), &vars, false).HasError())
	require.Len(t, vars, 2)
	byName := map[string]variableModel{vars[0].Name.ValueString(): vars[0], vars[1].Name.ValueString(): vars[1]}
	assert.True(t, byName["ro"].IsReadOnly.ValueBool())
	assert.False(t, byName["rw"].IsReadOnly.ValueBool())
}

func TestFlattenVariableGroup_keyVaultLastRefreshed(t *testing.T) {
	r := &VariableGroupResource{}
	id := 8
	endpoint := uuid.MustParse(testVGEndpointID)
	refreshed := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	vg := &taskagent.VariableGroup{
		Id:   &id,
		Name: converter.String("kv"),
		Type: converter.String(azureKeyVaultType),
		ProviderData: map[string]interface{}{
			"vault":             "my-vault",
			"serviceEndpointId": endpoint.String(),
			"lastRefreshedOn":   refreshed.Format(time.RFC3339),
		},
		Variables: &map[string]interface{}{
			"secret1": map[string]interface{}{"contentType": "text", "enabled": true, "isSecret": true},
		},
	}

	model, diags := r.flattenToModel(context.Background(), vg, testVGProjectID, nil)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, azureKeyVaultType, model.Type.ValueString())

	var kv []keyVaultModel
	require.False(t, model.KeyVault.ElementsAs(context.Background(), &kv, false).HasError())
	require.Len(t, kv, 1)
	assert.Equal(t, "my-vault", kv[0].Name.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", kv[0].LastRefreshedOn.ValueString())

	var vars []variableModel
	require.False(t, model.Variable.ElementsAs(context.Background(), &vars, false).HasError())
	require.Len(t, vars, 1)
	assert.False(t, vars[0].IsReadOnly.ValueBool(), "key vault variables are never read only")
}

func newVariableGroupResource(t *testing.T) (*VariableGroupResource, *azdosdkmocks.MockTaskagentClient, *azdosdkmocks.MockBuildClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	taskMock := azdosdkmocks.NewMockTaskagentClient(ctrl)
	buildMock := azdosdkmocks.NewMockBuildClient(ctrl)
	r := &VariableGroupResource{client: &client.AggregatedClient{
		TaskAgentClient: taskMock,
		BuildClient:     buildMock,
		Ctx:             context.Background(),
	}}
	return r, taskMock, buildMock
}

// TestVariableGroupResource_Update_keepsSharedProjects is the defect test for an
// update that used to send only the owning project's reference and so unshared a
// group that had been shared to another project.
func TestVariableGroupResource_Update_keepsSharedProjects(t *testing.T) {
	ctx := context.Background()
	r, taskMock, buildMock := newVariableGroupResource(t)
	sch := variableGroupSchema(t)
	owner := uuid.MustParse(testVGProjectID)
	other := uuid.MustParse(testVGOtherID)
	groupID := 42

	current := &taskagent.VariableGroup{
		Id:   &groupID,
		Name: converter.String("old"),
		VariableGroupProjectReferences: &[]taskagent.VariableGroupProjectReference{
			{Name: converter.String("old"), ProjectReference: &taskagent.ProjectReference{Id: &owner}},
			{Name: converter.String("old"), ProjectReference: &taskagent.ProjectReference{Id: &other}},
		},
		Variables: &map[string]interface{}{"k": map[string]interface{}{"value": "v"}},
	}

	var sent *taskagent.VariableGroupParameters
	gomock.InOrder(
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(current, nil),
		taskMock.EXPECT().UpdateVariableGroup(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args taskagent.UpdateVariableGroupArgs) (*taskagent.VariableGroup, error) {
				sent = args.VariableGroupParameters
				return current, nil
			},
		),
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(current, nil),
	)
	buildMock.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).Return(&[]build.DefinitionResourceReference{}, nil)

	model := variableGroupModel{
		ID:          types.StringValue("42"),
		ProjectID:   types.StringValue(testVGProjectID),
		Name:        types.StringValue("new"),
		Description: types.StringValue("desc"),
		AllowAccess: types.BoolValue(false),
		Variable:    variableListOf(t, plainVariable("k", "v", false)),
		KeyVault:    types.ListNull(types.ObjectType{AttrTypes: keyVaultAttrTypes}),
		Type:        types.StringValue("Vsts"),
		IsShared:    types.BoolValue(true),
		CreatedBy:   types.StringValue("c"),
		CreatedOn:   types.StringValue("o"),
		ModifiedBy:  types.StringValue("m"),
		ModifiedOn:  types.StringValue("o"),
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &model).HasError())
	plan := tfsdk.Plan{Schema: sch, Raw: state.Raw.Copy()}

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	refs := *sent.VariableGroupProjectReferences
	require.Len(t, refs, 2, "the update must keep the reference to the other project")
	assert.Equal(t, owner, *refs[0].ProjectReference.Id)
	assert.Equal(t, other, *refs[1].ProjectReference.Id)
}

// TestVariableGroupResource_Update_staleReadAfterWrite covers the service's
// eventual consistency: the GET issued right after the PUT may still serve the
// group as it was before. The state Update stores must hold what was planned
// (name, description, variables, their order, is_read_only and secret values),
// with allow_access taken from the authorise response and no error.
func TestVariableGroupResource_Update_staleReadAfterWrite(t *testing.T) {
	ctx := context.Background()
	r, taskMock, buildMock := newVariableGroupResource(t)
	sch := variableGroupSchema(t)
	owner := uuid.MustParse(testVGProjectID)
	groupID := 42

	// What the service still serves after the write: the old name and
	// description, the old variables, nothing read only, no secret value.
	stale := &taskagent.VariableGroup{
		Id:          &groupID,
		Name:        converter.String("old"),
		Description: converter.String("old description"),
		Type:        converter.String("Vsts"),
		IsShared:    converter.Bool(false),
		ModifiedBy:  &webapi.IdentityRef{DisplayName: converter.String("Modifier")},
		VariableGroupProjectReferences: &[]taskagent.VariableGroupProjectReference{
			{Name: converter.String("old"), ProjectReference: &taskagent.ProjectReference{Id: &owner}},
		},
		Variables: &map[string]interface{}{
			"plain":  map[string]interface{}{"value": "old value", "isReadOnly": false},
			"locked": map[string]interface{}{"value": "old", "isReadOnly": false},
			"token":  map[string]interface{}{"isSecret": true},
		},
	}

	gomock.InOrder(
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(stale, nil),
		taskMock.EXPECT().UpdateVariableGroup(gomock.Any(), gomock.Any()).Return(stale, nil),
		taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(stale, nil),
	)
	buildMock.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args build.AuthorizeProjectResourcesArgs) (*[]build.DefinitionResourceReference, error) {
			require.Len(t, *args.Resources, 1)
			assert.True(t, *(*args.Resources)[0].Authorized, "the plan asks for allow_access")
			return &[]build.DefinitionResourceReference{{
				Id:         converter.String("42"),
				Type:       converter.String("variablegroup"),
				Authorized: converter.Bool(true),
			}}, nil
		},
	)

	prior := variableGroupModel{
		ID:          types.StringValue("42"),
		ProjectID:   types.StringValue(testVGProjectID),
		Name:        types.StringValue("old"),
		Description: types.StringValue("old description"),
		AllowAccess: types.BoolValue(false),
		Variable:    variableListOf(t, plainVariable("plain", "old value", false)),
		KeyVault:    types.ListNull(types.ObjectType{AttrTypes: keyVaultAttrTypes}),
		Type:        types.StringValue("Vsts"),
		IsShared:    types.BoolValue(false),
		CreatedBy:   types.StringValue("Creator"),
		CreatedOn:   types.StringValue("2026-12-04T06:14:18Z"),
		ModifiedBy:  types.StringValue("Creator"),
		ModifiedOn:  types.StringValue("2026-12-04T06:14:18Z"),
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &prior).HasError())

	secret := plainVariable("token", "", false)
	secret.IsSecret = types.BoolValue(true)
	secret.SecretValue = types.StringValue("s3cret")
	planned := prior
	planned.Name = types.StringValue("new")
	planned.Description = types.StringValue("new description")
	planned.AllowAccess = types.BoolValue(true)
	planned.Variable = variableListOf(
		t,
		secret,
		plainVariable("locked", "fixed", true),
		plainVariable("plain", "new value", false),
	)
	planned.ModifiedBy = types.StringUnknown()
	planned.ModifiedOn = types.StringUnknown()
	plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, plan.Set(ctx, &planned).HasError())

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got variableGroupModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, "new", got.Name.ValueString(), "name must be the planned one, not the stale read")
	assert.Equal(t, "new description", got.Description.ValueString())
	assert.True(t, got.AllowAccess.ValueBool(), "allow_access comes from the authorise response")
	assert.False(t, got.ModifiedBy.IsUnknown(), "computed attributes must be known after apply")
	assert.False(t, got.ModifiedOn.IsUnknown(), "computed attributes must be known after apply")

	var vars []variableModel
	require.False(t, got.Variable.ElementsAs(ctx, &vars, false).HasError())
	require.Len(t, vars, 3, "the variables are the planned ones")
	assert.Equal(t, "token", vars[0].Name.ValueString(), "plan order is kept")
	assert.Equal(t, "locked", vars[1].Name.ValueString())
	assert.Equal(t, "plain", vars[2].Name.ValueString())
	assert.True(t, vars[0].IsSecret.ValueBool())
	assert.Equal(t, "s3cret", vars[0].SecretValue.ValueString(), "the secret value is the planned one")
	assert.True(t, vars[1].IsReadOnly.ValueBool(), "is_read_only is the planned one, not the stale false")
	assert.Equal(t, "fixed", vars[1].Value.ValueString())
	assert.False(t, vars[2].IsReadOnly.ValueBool())
	assert.Equal(t, "new value", vars[2].Value.ValueString())
}

func TestVariableGroupResource_Update_readFailureIsReported(t *testing.T) {
	ctx := context.Background()
	r, taskMock, _ := newVariableGroupResource(t)
	sch := variableGroupSchema(t)
	taskMock.EXPECT().GetVariableGroup(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	model := variableGroupModel{
		ID:          types.StringValue("42"),
		ProjectID:   types.StringValue(testVGProjectID),
		Name:        types.StringValue("new"),
		Description: types.StringValue("desc"),
		AllowAccess: types.BoolValue(false),
		Variable:    variableListOf(t, plainVariable("k", "v", false)),
		KeyVault:    types.ListNull(types.ObjectType{AttrTypes: keyVaultAttrTypes}),
		Type:        types.StringValue("Vsts"),
		IsShared:    types.BoolValue(false),
		CreatedBy:   types.StringValue("c"),
		CreatedOn:   types.StringValue("o"),
		ModifiedBy:  types.StringValue("m"),
		ModifiedOn:  types.StringValue("o"),
	}
	state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, state.Set(ctx, &model).HasError())

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: sch, Raw: state.Raw.Copy()}}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: state.Raw.Copy()}, State: state}, &resp)
	require.True(t, resp.Diagnostics.HasError(), "a failed pre-update read must not be swallowed")
}

// TestVariableGroupResource_unauthorize is the defect test for Delete discarding
// the error of the unauthorise call.
func TestVariableGroupResource_unauthorize(t *testing.T) {
	t.Run("failure surfaces as a warning", func(t *testing.T) {
		r, _, buildMock := newVariableGroupResource(t)
		buildMock.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).Return(nil, errors.New("authorize failed"))

		diags := r.unauthorize(context.Background(), testVGProjectID, "42")
		require.Len(t, diags, 1)
		assert.Equal(t, diag.SeverityWarning, diags[0].Severity())
		assert.Contains(t, diags[0].Detail(), "authorize failed")
		assert.False(t, diags.HasError(), "the delete itself must still go ahead")
	})

	t.Run("success is silent and revokes authorisation", func(t *testing.T) {
		r, _, buildMock := newVariableGroupResource(t)
		buildMock.EXPECT().AuthorizeProjectResources(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args build.AuthorizeProjectResourcesArgs) (*[]build.DefinitionResourceReference, error) {
				require.Len(t, *args.Resources, 1)
				assert.False(t, *(*args.Resources)[0].Authorized)
				assert.Equal(t, "42", *(*args.Resources)[0].Id)
				return nil, nil
			},
		)
		assert.Empty(t, r.unauthorize(context.Background(), testVGProjectID, "42"))
	})
}
