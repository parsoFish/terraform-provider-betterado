//go:build all || policy_configuration

package configuration

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const policyConfigurationTestProject = "11111111-1111-1111-1111-111111111111"

// policyConfigurationTestAPI is a policy configuration as the service returns it.
func policyConfigurationTestAPI(id, revision int) *policy.PolicyConfiguration {
	typeID := uuid.MustParse("fa4e907d-c16b-4a4c-9dfa-4906e5d171dd")
	typeName := "Minimum number of reviewers"
	creator := "Ada Lovelace"
	yes, no := true, false
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID, DisplayName: &typeName},
		IsEnabled:           &yes,
		IsBlocking:          &no,
		IsDeleted:           &no,
		IsEnterpriseManaged: &no,
		CreatedBy:           &webapi.IdentityRef{DisplayName: &creator},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"minimumApproverCount": float64(2),
			"scope":                []interface{}{map[string]interface{}{"repositoryId": "r1"}},
		},
	}
}

const policyConfigurationTestSettingsJSON = `{"minimumApproverCount":2,"scope":[{"repositoryId":"r1"}]}`

// policyConfigurationTestRead runs one data source's Read against a mocked policy client.
func policyConfigurationTestRead(t *testing.T, ds datasource.DataSource, mock *azdosdkmocks.MockPolicyClient, config map[string]tftypes.Value) (*datasource.ReadResponse, schema.Schema) {
	t.Helper()
	configurable, ok := ds.(datasource.DataSourceWithConfigure)
	require.True(t, ok)
	cfgResp := &datasource.ConfigureResponse{}
	configurable.Configure(context.Background(), datasource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()},
	}, cfgResp)
	require.False(t, cfgResp.Diagnostics.HasError())

	var sresp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	s := sresp.Schema

	objType := s.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if v, set := config[name]; set {
			values[name] = v
		} else {
			values[name] = tftypes.NewValue(typ, nil)
		}
	}
	raw := tftypes.NewValue(objType, values)
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: raw}}, resp)
	return resp, s
}

func policyConfigurationTestMock(t *testing.T) *azdosdkmocks.MockPolicyClient {
	t.Helper()
	return azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
}

func policyConfigurationTestStrValue(v string) tftypes.Value {
	return tftypes.NewValue(tftypes.String, v)
}

func policyConfigurationTestNumValue(v int64) tftypes.Value {
	return tftypes.NewValue(tftypes.Number, v)
}

func TestUnitPolicyConfigurationDataSource_ReadsEveryField(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a policy.GetPolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
			assert.Equal(t, policyConfigurationTestProject, *a.Project)
			assert.Equal(t, 41, *a.ConfigurationId)
			return policyConfigurationTestAPI(41, 3), nil
		},
	)

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationDataSource(), mock, map[string]tftypes.Value{
		"id": policyConfigurationTestStrValue("41"), "project_id": policyConfigurationTestStrValue(policyConfigurationTestProject),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got policyConfigurationDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "41", got.ID.ValueString())
	assert.Equal(t, "fa4e907d-c16b-4a4c-9dfa-4906e5d171dd", got.TypeID.ValueString())
	assert.Equal(t, "Minimum number of reviewers", got.TypeDisplayName.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.False(t, got.Blocking.ValueBool())
	assert.False(t, got.IsDeleted.ValueBool())
	assert.False(t, got.IsEnterpriseManaged.ValueBool())
	assert.Equal(t, int64(3), got.Revision.ValueInt64())
	assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
	assert.JSONEq(t, policyConfigurationTestSettingsJSON, got.Settings.ValueString())
}

func TestUnitPolicyConfigurationDataSource_NotFoundIsAnError(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	status := http.StatusNotFound
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: &status})

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationDataSource(), mock, map[string]tftypes.Value{
		"id": policyConfigurationTestStrValue("41"), "project_id": policyConfigurationTestStrValue(policyConfigurationTestProject),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Policy configuration not found")
}

func TestUnitPolicyConfigurationDataSource_OtherErrorsAreReturned(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationDataSource(), mock, map[string]tftypes.Value{
		"id": policyConfigurationTestStrValue("41"), "project_id": policyConfigurationTestStrValue(policyConfigurationTestProject),
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
	assert.NotContains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}

func TestUnitPolicyConfigurationDataSource_NonNumericIDIsRejectedWithoutACall(t *testing.T) {
	mock := policyConfigurationTestMock(t)
	mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

	resp, _ := policyConfigurationTestRead(t, NewPolicyConfigurationDataSource(), mock, map[string]tftypes.Value{
		"id": policyConfigurationTestStrValue("abc"), "project_id": policyConfigurationTestStrValue(policyConfigurationTestProject),
	})
	require.True(t, resp.Diagnostics.HasError())
}

func TestUnitPolicyConfigurationDataSource_IDValidator(t *testing.T) {
	var sresp datasource.SchemaResponse
	NewPolicyConfigurationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
	strAttr, ok := sresp.Schema.Attributes["id"].(schema.StringAttribute)
	require.True(t, ok)
	require.True(t, strAttr.IsRequired())

	check := func(value string) bool {
		var failed bool
		for _, v := range strAttr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return !failed
	}
	for _, ok := range []string{"1", "41", "2147483000"} {
		assert.True(t, check(ok), ok)
	}
	for _, bad := range []string{"", "0", "-3", "abc", "1.5", "07", " 4"} {
		assert.False(t, check(bad), bad)
	}
}

func TestUnitPolicyConfigurationViewOf_AbsentFieldsReadAsNullOrFalse(t *testing.T) {
	view, err := policyConfigurationViewOf(&policy.PolicyConfiguration{})
	require.NoError(t, err)
	assert.True(t, view.TypeID.IsNull())
	assert.True(t, view.TypeDisplayName.IsNull())
	assert.True(t, view.Revision.IsNull())
	assert.True(t, view.CreatedBy.IsNull())
	assert.True(t, view.CreatedDate.IsNull())
	assert.True(t, view.Settings.IsNull())
	assert.False(t, view.Enabled.ValueBool())
	assert.False(t, view.Blocking.ValueBool())
	assert.False(t, view.IsDeleted.ValueBool())

	_, err = policyConfigurationViewOf(nil)
	require.Error(t, err)

	_, err = policyConfigurationViewOf(&policy.PolicyConfiguration{Settings: map[string]interface{}{"f": func() {}}})
	require.Error(t, err, "settings that cannot be encoded as JSON are an error, not an empty document")
}
