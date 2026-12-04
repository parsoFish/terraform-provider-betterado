//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// projectHistoryRead runs the data source's Read with the given min_revision
// (nil leaves it unset) against a mocked history client.
func projectHistoryRead(t *testing.T, minRevision *int64, setup func(m *azdosdkmocks.MockProjecthistoryClient)) (*datasource.ReadResponse, projectHistoryDataModel) {
	t.Helper()
	m := azdosdkmocks.NewMockProjecthistoryClient(gomock.NewController(t))
	setup(m)
	d := &ProjectHistoryDataSource{client: &client.AggregatedClient{ProjectHistoryClient: m, Ctx: context.Background()}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)

	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	if minRevision != nil {
		values["min_revision"] = tftypes.NewValue(tftypes.Number, *minRevision)
	}
	raw := tftypes.NewValue(objType, values)
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), req, resp)

	var model projectHistoryDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func TestProjectHistoryDataSource_ReadsRevisionsFromMinRevision(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	state := adocore.ProjectStateValues.Deleting
	visibility := adocore.ProjectVisibilityValues.Private
	updated := time.Date(2026, 7, 4, 6, 44, 18, 150_000_000, time.UTC)
	revision, version := uint64(10160), uint64(3)
	min := int64(10160)

	resp, model := projectHistoryRead(t, &min, func(m *azdosdkmocks.MockProjecthistoryClient) {
		m.EXPECT().GetProjectHistory(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, got *int64) ([]adocore.ProjectInfo, error) {
			require.NotNil(t, got)
			assert.Equal(t, int64(10160), *got)
			return []adocore.ProjectInfo{{
				Id:             &id,
				Name:           converter.String("demo"),
				Description:    converter.String("a description"),
				State:          &state,
				Visibility:     &visibility,
				Revision:       &revision,
				Version:        &version,
				LastUpdateTime: &azuredevops.Time{Time: updated},
				Properties: &[]adocore.ProjectProperty{
					{Name: converter.String("System.Source"), Value: "portal"},
					{Name: converter.String("count"), Value: float64(7)},
					{Name: converter.String("empty")},
				},
			}}, nil
		})
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "project-history-10160", model.ID.ValueString())
	var entries []projectHistoryEntryModel
	require.False(t, model.Projects.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 1)
	e := entries[0]
	assert.Equal(t, id.String(), e.ID.ValueString())
	assert.Equal(t, "demo", e.Name.ValueString())
	assert.Equal(t, "a description", e.Description.ValueString())
	assert.Equal(t, "deleting", e.State.ValueString())
	assert.Equal(t, "private", e.Visibility.ValueString())
	assert.Equal(t, int64(10160), e.Revision.ValueInt64())
	assert.Equal(t, int64(3), e.Version.ValueInt64())
	assert.Equal(t, "2026-07-04T06:44:18.15Z", e.LastUpdateTime.ValueString())
	props := map[string]string{}
	require.False(t, e.Properties.ElementsAs(context.Background(), &props, false).HasError())
	assert.Equal(t, map[string]string{"System.Source": "portal", "count": "7", "empty": ""}, props)
}

func TestProjectHistoryDataSource_NoMinRevisionAsksForTheWholeHistory(t *testing.T) {
	t.Parallel()
	resp, model := projectHistoryRead(t, nil, func(m *azdosdkmocks.MockProjecthistoryClient) {
		m.EXPECT().GetProjectHistory(gomock.Any(), nil).Return([]adocore.ProjectInfo{{}}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "project-history", model.ID.ValueString())
	var entries []projectHistoryEntryModel
	require.False(t, model.Projects.ElementsAs(context.Background(), &entries, false).HasError())
	require.Len(t, entries, 1)
	assert.True(t, entries[0].Name.IsNull(), "a value the service omits is null")
	assert.Empty(t, entries[0].Properties.Elements(), "properties are empty, never null")
}

func TestProjectHistoryDataSource_ServiceErrorIsReturned(t *testing.T) {
	t.Parallel()
	resp, _ := projectHistoryRead(t, nil, func(m *azdosdkmocks.MockProjecthistoryClient) {
		m.EXPECT().GetProjectHistory(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestProjectHistoryDataSource_MinRevisionRejectsNegative(t *testing.T) {
	t.Parallel()
	d := NewProjectHistoryDataSource()
	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	attr, ok := schemaResp.Schema.Attributes["min_revision"].(datasourceschema.Int64Attribute)
	require.True(t, ok)
	assert.True(t, attr.Optional)

	check := func(v int64) bool {
		for _, val := range attr.Validators {
			resp := &validator.Int64Response{}
			val.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(v)}, resp)
			if resp.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	assert.True(t, check(0))
	assert.True(t, check(10160))
	assert.False(t, check(-1))
}
