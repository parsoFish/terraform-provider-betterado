//go:build all || core

package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/projectproperties"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectsPropertiesFakeClient records every request and answers from a function.
type projectsPropertiesFakeClient struct {
	calls   []projectproperties.GetProjectsPropertiesArgs
	respond func(args projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error)
}

func (f *projectsPropertiesFakeClient) GetProjectsProperties(_ context.Context, args *projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
	f.calls = append(f.calls, *args)
	return f.respond(*args)
}

func projectsPropertiesEntry(id uuid.UUID, kv map[string]interface{}) core.ProjectProperties {
	props := make([]core.ProjectProperty, 0, len(kv))
	for k, v := range kv {
		props = append(props, core.ProjectProperty{Name: converter.String(k), Value: v})
	}
	return core.ProjectProperties{ProjectId: &id, Properties: &props}
}

func projectsPropertiesRead(t *testing.T, fake *projectsPropertiesFakeClient, ids []string, keys []string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	ds := &ProjectsPropertiesDataSource{client: &client.AggregatedClient{ProjectPropertiesClient: fake, Ctx: ctx}}

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	strList := func(typ tftypes.Type, vals []string) tftypes.Value {
		elems := make([]tftypes.Value, 0, len(vals))
		for _, v := range vals {
			elems = append(elems, tftypes.NewValue(tftypes.String, v))
		}
		return tftypes.NewValue(typ, elems)
	}
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["project_ids"] = strList(objType.AttributeTypes["project_ids"], ids)
	if keys != nil {
		vals["keys"] = strList(objType.AttributeTypes["keys"], keys)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func projectsPropertiesOf(t *testing.T, resp *datasource.ReadResponse, id string) map[string]string {
	t.Helper()
	var props types.Map
	diags := resp.State.GetAttribute(context.Background(), path.Root("projects").AtMapKey(id).AtName("properties"), &props)
	require.False(t, diags.HasError(), "%v", diags)
	out := map[string]string{}
	require.False(t, props.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func TestProjectPropertiesDataSource_Read_ReturnsPropertiesByProjectID(t *testing.T) {
	other := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	fake := &projectsPropertiesFakeClient{respond: func(_ projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
		return &[]core.ProjectProperties{
			projectsPropertiesEntry(testProjectID, map[string]interface{}{"System.Foo": "1", "Team.Count": float64(3), "Team.Null": nil}),
			projectsPropertiesEntry(other, nil),
		}, nil
	}}

	resp := projectsPropertiesRead(t, fake, []string{other.String(), testProjectID.String()}, []string{"System.*"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, map[string]string{"System.Foo": "1", "Team.Count": "3", "Team.Null": ""}, projectsPropertiesOf(t, resp, testProjectID.String()))
	assert.Empty(t, projectsPropertiesOf(t, resp, other.String()), "a project without properties has an empty map")

	require.Len(t, fake.calls, 1, "the ids are sent sorted, in one request")
	assert.Equal(t, []uuid.UUID{testProjectID, other}, *fake.calls[0].ProjectIds)
	assert.Equal(t, []string{"System.*"}, *fake.calls[0].Properties)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	assert.Contains(t, id.ValueString(), "project-properties#")
}

func TestProjectPropertiesDataSource_Read_OmitsTheFilterWhenNoKeysAreSet(t *testing.T) {
	fake := &projectsPropertiesFakeClient{respond: func(_ projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
		return &[]core.ProjectProperties{projectsPropertiesEntry(testProjectID, map[string]interface{}{"a": "b"})}, nil
	}}
	resp := projectsPropertiesRead(t, fake, []string{testProjectID.String()}, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, fake.calls, 1)
	assert.Nil(t, fake.calls[0].Properties)
}

func TestProjectPropertiesDataSource_Read_BatchesLargeIDLists(t *testing.T) {
	total := projectsPropertiesBatchSize*2 + 1
	ids := make([]string, 0, total)
	for i := 0; i < total; i++ {
		ids = append(ids, uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", i+1)).String())
	}
	fake := &projectsPropertiesFakeClient{respond: func(args projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
		out := make([]core.ProjectProperties, 0, len(*args.ProjectIds))
		for _, id := range *args.ProjectIds {
			out = append(out, projectsPropertiesEntry(id, map[string]interface{}{"k": id.String()}))
		}
		return &out, nil
	}}

	resp := projectsPropertiesRead(t, fake, ids, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.calls, 3)
	assert.Len(t, *fake.calls[0].ProjectIds, projectsPropertiesBatchSize)
	assert.Len(t, *fake.calls[2].ProjectIds, 1)
	assert.Equal(t, map[string]string{"k": ids[total-1]}, projectsPropertiesOf(t, resp, ids[total-1]))
}

func TestProjectPropertiesDataSource_Read_ReturnsTheServiceError(t *testing.T) {
	fake := &projectsPropertiesFakeClient{respond: func(_ projectproperties.GetProjectsPropertiesArgs) (*[]core.ProjectProperties, error) {
		return nil, errors.New("VS800075: the project does not exist")
	}}
	resp := projectsPropertiesRead(t, fake, []string{testProjectID.String()}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "VS800075")
}

func TestProjectPropertiesParseIDs(t *testing.T) {
	ids, err := projectsPropertiesParseIDs([]string{
		"BBBBBBBB-BBBB-BBBB-BBBB-BBBBBBBBBBBB", "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
	})
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{
		uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"), uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"),
	}, ids, "case-insensitive duplicates collapse and the ids are sorted")

	_, err = projectsPropertiesParseIDs([]string{"not-a-uuid"})
	require.Error(t, err)
}

func TestProjectPropertiesDataSource_SchemaValidatesIDs(t *testing.T) {
	ds := NewProjectsPropertiesDataSource()
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	ids := schemaResp.Schema.Attributes["project_ids"]
	assert.True(t, ids.IsRequired())
	assert.True(t, schemaResp.Schema.Attributes["keys"].IsOptional())
	assert.True(t, schemaResp.Schema.Attributes["projects"].IsComputed())
}
