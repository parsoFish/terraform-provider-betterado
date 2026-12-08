//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const checkConfigTestProject = "11111111-2222-3333-4444-555555555555"

func checkConfigTestCheck(id int, name, resType, resID string) pipelineschecksextras.CheckConfiguration {
	version, timeout := 3, 1440
	typeID := uuid.MustParse("fe1de3ee-a436-41b4-bb20-f6eb4cb879a7")
	typeName := "Task Check"
	by := "Ada Lovelace"
	issueType := pipelineschecksextras.CheckIssueTypeValues.Warning
	message := "something to look at"
	return pipelineschecksextras.CheckConfiguration{
		Id:        &id,
		Version:   &version,
		Timeout:   &timeout,
		Resource:  &pipelineschecksextras.Resource{Id: &resID, Type: &resType},
		Type:      &pipelineschecksextras.CheckType{Id: &typeID, Name: &typeName},
		CreatedBy: &webapi.IdentityRef{DisplayName: &by},
		CreatedOn: &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Issue:     &pipelineschecksextras.CheckIssue{Type: &issueType, Message: &message},
		Settings:  map[string]interface{}{"displayName": name, "definitionRef": map[string]interface{}{"id": "abc"}},
	}
}

func checkConfigTestNotFound() error {
	status := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &status}
}

func checkConfigTestClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockPipelineschecksextrasClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}, mock
}

// checkConfigTestObject builds an object value of the given type: attributes named in set
// take that value (a tftypes.Value is used as is), every other attribute is null.
func checkConfigTestObject(t *testing.T, typ tftypes.Type, set map[string]interface{}) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, at := range obj.AttributeTypes {
		switch v := set[name].(type) {
		case nil:
			vals[name] = tftypes.NewValue(at, nil)
		case tftypes.Value:
			vals[name] = v
		default:
			vals[name] = tftypes.NewValue(at, v)
		}
	}
	return tftypes.NewValue(obj, vals)
}

// checkConfigTestRead builds a config from the attribute map (unset attributes null) and runs Read.
func checkConfigTestRead(t *testing.T, ds datasource.DataSource, set map[string]interface{}) (*datasource.ReadResponse, tfsdk.State) {
	t.Helper()
	var sch datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)
	require.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())

	raw := checkConfigTestObject(t, sch.Schema.Type().TerraformType(context.Background()), set)
	cfg := tfsdk.Config{Schema: sch.Schema, Raw: raw}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: raw}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp, resp.State
}

func TestUnitCheckConfigurationData_ReadByID(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	var asked pipelineschecksextras.GetCheckConfigurationArgs
	mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			asked = a
			check := checkConfigTestCheck(41, "Contoso gate", "environment", "7")
			return &check, nil
		},
	)
	ds := &CheckConfigurationDataSource{client: c}

	resp, state := checkConfigTestRead(t, ds, map[string]interface{}{"project_id": checkConfigTestProject, "id": "41"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got checkConfigurationDataModel
	require.False(t, state.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.Equal(t, checkConfigTestProject, got.ProjectID.ValueString())
	assert.Equal(t, "fe1de3ee-a436-41b4-bb20-f6eb4cb879a7", got.CheckTypeID.ValueString())
	assert.Equal(t, "Task Check", got.CheckTypeName.ValueString())
	assert.Equal(t, "7", got.TargetResourceID.ValueString())
	assert.Equal(t, "environment", got.TargetResourceType.ValueString())
	assert.Equal(t, "Contoso gate", got.DisplayName.ValueString())
	assert.EqualValues(t, 1440, got.Timeout.ValueInt64())
	assert.EqualValues(t, 3, got.Version.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedOn.ValueString())
	assert.True(t, got.ModifiedBy.IsNull(), "an absent modifier is null, not empty")
	assert.True(t, got.ModifiedOn.IsNull())
	var issue struct {
		Type            types.String `tfsdk:"type"`
		Message         types.String `tfsdk:"message"`
		DetailedMessage types.String `tfsdk:"detailed_message"`
	}
	require.False(t, got.Issue.As(context.Background(), &issue, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "warning", issue.Type.ValueString())
	assert.Equal(t, "something to look at", issue.Message.ValueString())
	assert.True(t, issue.DetailedMessage.IsNull())

	require.NotNil(t, asked.Id)
	assert.Equal(t, 41, *asked.Id)
	assert.Equal(t, checkConfigTestProject, *asked.Project)
	require.NotNil(t, asked.Expand, "settings must be expanded or the settings come back empty")
	assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *asked.Expand)
}

func TestUnitCheckConfigurationData_ReadByIDNotFound(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, checkConfigTestNotFound())
	resp, _ := checkConfigTestRead(t, &CheckConfigurationDataSource{client: c}, map[string]interface{}{"project_id": checkConfigTestProject, "id": "41"})
	require.True(t, resp.Diagnostics.HasError(), "a data source must fail on a missing check")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitCheckConfigurationData_ReadByIDOtherErrorIsNotGone(t *testing.T) {
	c, mock := checkConfigTestClient(t)
	mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("service unavailable"))
	resp, _ := checkConfigTestRead(t, &CheckConfigurationDataSource{client: c}, map[string]interface{}{"project_id": checkConfigTestProject, "id": "41"})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
	assert.NotContains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitCheckConfigurationData_RejectsNonNumericID(t *testing.T) {
	c, _ := checkConfigTestClient(t)
	resp, _ := checkConfigTestRead(t, &CheckConfigurationDataSource{client: c}, map[string]interface{}{"project_id": checkConfigTestProject, "id": "forty"})
	require.True(t, resp.Diagnostics.HasError())
}

// The settings of a check can hold a secret the service echoes (the function key of an Invoke Azure
// Function check, the headers of a REST API check), and a data source returns no secret value: none of
// the three check configuration data sources has an attribute that carries the settings.
func TestUnitCheckConfigurationData_ReturnsNoSettingsThatCouldHoldASecret(t *testing.T) {
	ctx := context.Background()
	var one datasource.SchemaResponse
	NewCheckConfigurationDataSource().Schema(ctx, datasource.SchemaRequest{}, &one)
	assert.NotContains(t, one.Schema.Attributes, "settings_json")

	for name, d := range map[string]datasource.DataSource{
		"betterado_check_configurations":       NewCheckConfigurationsDataSource(),
		"betterado_check_configurations_query": NewCheckConfigurationsQueryDataSource(),
	} {
		var many datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &many)
		list, ok := many.Schema.Attributes["checks"].(schema.ListNestedAttribute)
		require.True(t, ok, "%s lists its checks", name)
		assert.NotContains(t, list.NestedObject.Attributes, "settings_json", name)
		assert.Contains(t, list.NestedObject.Attributes, "display_name", name)
	}
}

func TestUnitCheckConfigurationData_AbsentSettingsGiveNoDisplayName(t *testing.T) {
	check := checkConfigTestCheck(1, "x", "queue", "5")
	check.Settings = nil
	entry, err := flattenCheckConfigEntry(&check)
	require.NoError(t, err)
	assert.True(t, entry.DisplayName.IsNull())
}

func TestUnitCheckConfigurationData_FlattenRefusesAnIdlessCheck(t *testing.T) {
	_, err := flattenCheckConfigEntry(&pipelineschecksextras.CheckConfiguration{})
	require.Error(t, err)
	_, err = flattenCheckConfigEntry(nil)
	require.Error(t, err)
}
