//go:build all || pipelines

package pipelines

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adoPipelines "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelines"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func pipelinesListDSItem(id int, name, folder string, revision int) adoPipelines.Pipeline {
	return adoPipelines.Pipeline{
		Id:       converter.Int(id),
		Name:     converter.String(name),
		Folder:   converter.String(folder),
		Revision: converter.Int(revision),
	}
}

func pipelinesListDSSchema(t *testing.T) datasource.SchemaResponse {
	t.Helper()
	resp := datasource.SchemaResponse{}
	NewPipelinesDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

func TestPipelinesDataSource_Metadata(t *testing.T) {
	t.Parallel()
	resp := &datasource.MetadataResponse{}
	NewPipelinesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_pipelines", resp.TypeName)
}

func TestPipelinesDataSource_Schema(t *testing.T) {
	t.Parallel()
	resp := pipelinesListDSSchema(t)
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
	assert.True(t, resp.Schema.Attributes["pipelines"].IsComputed())
}

func TestFlattenPipelinesListItems_MapsEveryFieldAndKeepsServerOrder(t *testing.T) {
	t.Parallel()
	got := flattenPipelinesListItems([]adoPipelines.Pipeline{
		pipelinesListDSItem(7, "alpha", `\ci`, 3),
		pipelinesListDSItem(2, "beta", `\`, 1),
		{},
	})
	require.Len(t, got, 3)
	assert.Equal(t, int64(7), got[0].ID.ValueInt64())
	assert.Equal(t, "alpha", got[0].Name.ValueString())
	assert.Equal(t, `\ci`, got[0].Folder.ValueString())
	assert.Equal(t, int64(3), got[0].Revision.ValueInt64())
	assert.Equal(t, "beta", got[1].Name.ValueString())
	assert.Equal(t, "", got[2].Name.ValueString(), "an omitted name is empty")
	assert.Equal(t, int64(0), got[2].ID.ValueInt64())
}

func TestCollectPipelinesList_FollowsTheContinuationToken(t *testing.T) {
	t.Parallel()
	var tokens []string
	page := func(_ context.Context, project string, top int, token string) ([]adoPipelines.Pipeline, string, error) {
		assert.Equal(t, "proj", project)
		assert.Equal(t, pipelinesListDataSourcePageSize, top)
		tokens = append(tokens, token)
		switch token {
		case "":
			return []adoPipelines.Pipeline{pipelinesListDSItem(1, "a", `\`, 1)}, "a", nil
		case "a":
			return []adoPipelines.Pipeline{pipelinesListDSItem(2, "b", `\`, 1)}, "b", nil
		default:
			return []adoPipelines.Pipeline{pipelinesListDSItem(3, "c", `\`, 1)}, "", nil
		}
	}
	got, err := collectPipelinesList(context.Background(), "proj", page)
	require.NoError(t, err)
	assert.Equal(t, []string{"", "a", "b"}, tokens)
	require.Len(t, got, 3)
	assert.Equal(t, "c", *got[2].Name)
}

func TestCollectPipelinesList_RepeatedTokenDoesNotSpin(t *testing.T) {
	t.Parallel()
	calls := 0
	page := func(context.Context, string, int, string) ([]adoPipelines.Pipeline, string, error) {
		calls++
		return []adoPipelines.Pipeline{pipelinesListDSItem(1, "a", `\`, 1)}, "same", nil
	}
	_, err := collectPipelinesList(context.Background(), "proj", page)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "continuation token")
	assert.LessOrEqual(t, calls, 3)
}

func TestCollectPipelinesList_PageErrorIsReturned(t *testing.T) {
	t.Parallel()
	page := func(context.Context, string, int, string) ([]adoPipelines.Pipeline, string, error) {
		return nil, "", errors.New("boom")
	}
	_, err := collectPipelinesList(context.Background(), "proj", page)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom")
}

func TestCollectPipelinesList_HonoursCancellation(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	page := func(context.Context, string, int, string) ([]adoPipelines.Pipeline, string, error) {
		return nil, "", nil
	}
	_, err := collectPipelinesList(ctx, "proj", page)
	require.ErrorIs(t, err, context.Canceled)
}

func pipelinesListDSRead(t *testing.T, ds *PipelinesDataSource, project string) (datasource.ReadResponse, error) {
	t.Helper()
	sch := pipelinesListDSSchema(t).Schema
	objType := sch.Type().TerraformType(context.Background())
	attrTypes := objType.(tftypes.Object).AttributeTypes
	vals := map[string]tftypes.Value{}
	for k, typ := range attrTypes {
		vals[k] = tftypes.NewValue(typ, nil)
	}
	vals["project_id"] = tftypes.NewValue(tftypes.String, project)
	cfg := tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, vals)}
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	return resp, nil
}

func TestPipelinesDataSource_ReadSetsStateFromTheCollectedPages(t *testing.T) {
	t.Parallel()
	ds := &PipelinesDataSource{client: &client.AggregatedClient{}}
	ds.listPage = func(_ context.Context, _ string, _ int, token string) ([]adoPipelines.Pipeline, string, error) {
		if token == "" {
			return []adoPipelines.Pipeline{pipelinesListDSItem(11, "one", `\a`, 2)}, "one", nil
		}
		return []adoPipelines.Pipeline{pipelinesListDSItem(12, "two", `\`, 1)}, "", nil
	}
	resp, _ := pipelinesListDSRead(t, ds, "proj")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model pipelinesListDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj", model.ID.ValueString())
	assert.Equal(t, "proj", model.ProjectID.ValueString())
	require.Len(t, model.Pipelines, 2)
	assert.Equal(t, int64(11), model.Pipelines[0].ID.ValueInt64())
	assert.Equal(t, int64(12), model.Pipelines[1].ID.ValueInt64())
}

func TestPipelinesDataSource_ReadEmptyProjectGivesEmptyList(t *testing.T) {
	t.Parallel()
	ds := &PipelinesDataSource{client: &client.AggregatedClient{}}
	ds.listPage = func(context.Context, string, int, string) ([]adoPipelines.Pipeline, string, error) {
		return nil, "", nil
	}
	resp, _ := pipelinesListDSRead(t, ds, "proj")
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model pipelinesListDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.NotNil(t, model.Pipelines)
	assert.Empty(t, model.Pipelines)
}

func TestPipelinesDataSource_ReadSurfacesAnApiError(t *testing.T) {
	t.Parallel()
	ds := &PipelinesDataSource{client: &client.AggregatedClient{}}
	ds.listPage = func(context.Context, string, int, string) ([]adoPipelines.Pipeline, string, error) {
		return nil, "", errors.New("the project does not exist")
	}
	resp, _ := pipelinesListDSRead(t, ds, "proj")
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "the project does not exist")
}

func TestPipelinesDataSource_ReadWithoutClientFails(t *testing.T) {
	t.Parallel()
	resp, _ := pipelinesListDSRead(t, &PipelinesDataSource{}, "proj")
	require.True(t, resp.Diagnostics.HasError())
}
