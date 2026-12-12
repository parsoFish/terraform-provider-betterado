//go:build all || serviceendpoint_generic_v2

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func gv2ReadData(t *testing.T, ds *ServiceEndpointGenericV2DataSource, values map[string]string) (*datasource.ReadResponse, serviceEndpointGenericV2DataModel) {
	t.Helper()
	resp := readDS(t, ds, values)
	var got serviceEndpointGenericV2DataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestGenericV2DataSource_ExactlyOneOfIDAndName(t *testing.T) {
	ds := &ServiceEndpointGenericV2DataSource{}
	validate := func(values map[string]string) bool {
		failed := false
		cfg := dataSourceConfig(t, ds, values)
		for _, v := range ds.ConfigValidators(context.Background()) {
			resp := &datasource.ValidateConfigResponse{}
			v.ValidateDataSource(context.Background(), datasource.ValidateConfigRequest{Config: cfg}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		return failed
	}
	assert.False(t, validate(map[string]string{"project_id": "p", "id": gv2EpID.String()}))
	assert.False(t, validate(map[string]string{"project_id": "p", "name": "n"}))
	assert.True(t, validate(map[string]string{"project_id": "p"}))
	assert.True(t, validate(map[string]string{"project_id": "p", "id": gv2EpID.String(), "name": "n"}))
}

func TestGenericV2DataSource_ReadByID(t *testing.T) {
	r, se := gv2Resource(t)
	ds := &ServiceEndpointGenericV2DataSource{client: r.client}
	ep := gv2Endpoint(gv2Owner, gv2ShareA)
	ep.Data = &map[string]string{"k": "v"}
	(*ep.ServiceEndpointProjectReferences)[0].ProjectReference.Name = converter.String("The Project") // the queried project, by name
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &gv2EpID,
		Project:    converter.String("the project"),
	}).Return(ep, nil)

	resp, got := gv2ReadData(t, ds, map[string]string{"project_id": "the project", "id": gv2EpID.String()})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "ep-name", got.Name.ValueString())
	assert.Equal(t, map[string]string{"k": "v"}, seGenericV2MapToStringMap(context.Background(), got.Data))
	assert.True(t, got.Data.Equal(got.Parameters), "parameters mirrors data so the value can feed the resource")
	assert.True(t, got.IsReady.ValueBool())
	assert.True(t, got.IsShared.ValueBool())
	assert.Equal(t, "library", got.Owner.ValueString())
	assert.Equal(t, "A User", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, []string{gv2ShareA.String()}, gv2SetValues(t, got.SharedProjectIDs), "the project queried by name is not listed")
}

func TestGenericV2DataSource_ReadByNameExcludesTheQueriedProject(t *testing.T) {
	r, se := gv2Resource(t)
	ds := &ServiceEndpointGenericV2DataSource{client: r.client}
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
		Project:       converter.String(gv2Owner.String()),
		EndpointNames: &[]string{"ep-name"},
	}).Return(&[]serviceendpoint.ServiceEndpoint{*gv2Endpoint(gv2Owner, gv2ShareA)}, nil)

	resp, got := gv2ReadData(t, ds, map[string]string{"project_id": gv2Owner.String(), "name": "ep-name"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, gv2EpID.String(), got.ID.ValueString())
	assert.Equal(t, []string{gv2ShareA.String()}, gv2SetValues(t, got.SharedProjectIDs))
	assert.Empty(t, got.Data.Elements(), "no data is an empty map, never null or stale")
}

func TestGenericV2DataSource_NotFoundAndErrors(t *testing.T) {
	r, se := gv2Resource(t)
	ds := &ServiceEndpointGenericV2DataSource{client: r.client}
	se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), gomock.Any()).Return(&[]serviceendpoint.ServiceEndpoint{}, nil)
	resp, _ := gv2ReadData(t, ds, map[string]string{"project_id": "p", "name": "missing"})
	assert.True(t, resp.Diagnostics.HasError())

	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, nil)
	resp, _ = gv2ReadData(t, ds, map[string]string{"project_id": "p", "id": gv2EpID.String()})
	assert.True(t, resp.Diagnostics.HasError())

	resp, _ = gv2ReadData(t, ds, map[string]string{"project_id": "p", "id": "nope"})
	assert.True(t, resp.Diagnostics.HasError())
}
