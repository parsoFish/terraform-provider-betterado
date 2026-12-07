//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func requiredTemplateNewDataSource(t *testing.T) (*RequiredTemplateDataSource, *azdosdkmocks.MockPipelineschecksextrasClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return &RequiredTemplateDataSource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}}, mock
}

func requiredTemplateReadDataSource(t *testing.T, ds datasource.DataSource, cfg map[string]string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range cfg {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func TestRequiredTemplateDataSource_ReadByID(t *testing.T) {
	ds, mock := requiredTemplateNewDataSource(t)
	mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			assert.Equal(t, 42, *a.Id)
			assert.Equal(t, pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings, *a.Expand)
			return requiredTemplateAPICheck(42, 2, 600), nil
		},
	)

	resp := requiredTemplateReadDataSource(t, ds, map[string]string{"project_id": requiredTemplateTestProjectID, "id": "42"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got requiredTemplateDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "42", got.ID.ValueString())
	assert.Equal(t, "endpoint-1", got.TargetResourceID.ValueString())
	assert.Equal(t, "endpoint", got.TargetResourceType.ValueString())
	assert.Equal(t, int64(600), got.Timeout.ValueInt64())
	assert.Equal(t, int64(2), got.Version.ValueInt64())
	assert.Equal(t, "Creator", got.CreatedBy.ValueString())
	assert.Equal(t, "my endpoint", got.TargetResourceName.ValueString())
	require.Len(t, got.RequiredTemplate.Elements(), 1)
	item := got.RequiredTemplate.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, "azuregit", item["repository_type"].(types.String).ValueString())
	assert.Equal(t, "a/b.yml", item["template_path"].(types.String).ValueString())
}

func TestRequiredTemplateDataSource_ReadByTarget(t *testing.T) {
	otherType := uuid.MustParse("8c6f20a7-a545-4486-9777-f762fafe0d4d")
	t.Run("picks the required template check among the checks on the resource", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		approval := requiredTemplateAPICheck(7, 1, 10)
		approval.Type = &pipelineschecksextras.CheckType{Id: &otherType}
		wanted := requiredTemplateAPICheck(42, 2, 600)
		mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a pipelineschecksextras.GetCheckConfigurationsOnResourceArgs) (*[]pipelineschecksextras.CheckConfiguration, error) {
				assert.Equal(t, "endpoint", *a.ResourceType)
				assert.Equal(t, "endpoint-1", *a.ResourceId)
				return &[]pipelineschecksextras.CheckConfiguration{*approval, *wanted}, nil
			},
		)
		resp := requiredTemplateReadDataSource(t, ds, map[string]string{
			"project_id": requiredTemplateTestProjectID, "target_resource_id": "endpoint-1", "target_resource_type": "endpoint",
		})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got requiredTemplateDataModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "42", got.ID.ValueString())
	})
	t.Run("none configured is an error", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(&[]pipelineschecksextras.CheckConfiguration{}, nil)
		resp := requiredTemplateReadDataSource(t, ds, map[string]string{
			"project_id": requiredTemplateTestProjectID, "target_resource_id": "endpoint-1", "target_resource_type": "endpoint",
		})
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("several configured is an error", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		mock.EXPECT().GetCheckConfigurationsOnResource(gomock.Any(), gomock.Any()).Return(
			&[]pipelineschecksextras.CheckConfiguration{*requiredTemplateAPICheck(1, 1, 10), *requiredTemplateAPICheck(2, 1, 10)}, nil,
		)
		resp := requiredTemplateReadDataSource(t, ds, map[string]string{
			"project_id": requiredTemplateTestProjectID, "target_resource_id": "endpoint-1", "target_resource_type": "endpoint",
		})
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "look the check up by id")
	})
}

func TestRequiredTemplateDataSource_ReadByID_Errors(t *testing.T) {
	cfg := map[string]string{"project_id": requiredTemplateTestProjectID, "id": "42"}
	t.Run("404 is an error, not an empty result", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, requiredTemplateNotFound())
		assert.True(t, requiredTemplateReadDataSource(t, ds, cfg).Diagnostics.HasError())
	})
	t.Run("other API errors are returned", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		assert.True(t, requiredTemplateReadDataSource(t, ds, cfg).Diagnostics.HasError())
	})
	t.Run("a check of another type is refused", func(t *testing.T) {
		ds, mock := requiredTemplateNewDataSource(t)
		other := requiredTemplateAPICheck(42, 1, 10)
		otherType := uuid.MustParse("8c6f20a7-a545-4486-9777-f762fafe0d4d")
		other.Type = &pipelineschecksextras.CheckType{Id: &otherType}
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(other, nil)
		resp := requiredTemplateReadDataSource(t, ds, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not a required template check")
	})
}

func TestRequiredTemplateDataSource_Schema(t *testing.T) {
	var sResp datasource.SchemaResponse
	(&RequiredTemplateDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError())
	assert.True(t, sResp.Schema.Attributes["project_id"].IsRequired())
	for _, name := range []string{"timeout", "version", "required_template", "issue", "created_by", "modified_on", "check_type_name", "target_resource_name"} {
		assert.True(t, sResp.Schema.Attributes[name].IsComputed(), name)
	}
	validators := (&RequiredTemplateDataSource{}).ConfigValidators(context.Background())
	assert.Len(t, validators, 2)
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateDigitsValidators(), "42"))
	assert.False(t, requiredTemplateValidateString(t, requiredTemplateDigitsValidators(), "4a"))
}
