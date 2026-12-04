//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// tagDefinitionsRead runs Read with project_id (and include_inactive when set) on a mocked client.
func tagDefinitionsRead(t *testing.T, projectID string, includeInactive *bool, setup func(m *azdosdkmocks.MockTaggingClient)) (*datasource.ReadResponse, tagDefinitionsDataModel) {
	t.Helper()
	m := azdosdkmocks.NewMockTaggingClient(gomock.NewController(t))
	setup(m)
	d := &TagDefinitionsDataSource{client: &client.AggregatedClient{TaggingClient: m, Ctx: context.Background()}}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["project_id"] = tftypes.NewValue(tftypes.String, projectID)
	if includeInactive != nil {
		values["include_inactive"] = tftypes.NewValue(tftypes.Bool, *includeInactive)
	}
	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	d.Read(context.Background(), req, resp)

	var model tagDefinitionsDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return resp, model
}

func TestTagDefinitionsDataSource_ListsTheScopesDefinitions(t *testing.T) {
	t.Parallel()
	scope, id := uuid.New(), uuid.New()
	all := true
	resp, model := tagDefinitionsRead(t, scope.String(), &all, func(m *azdosdkmocks.MockTaggingClient) {
		m.EXPECT().ListTags(gomock.Any(), scope, true).Return([]adocore.WebApiTagDefinition{
			*tagDefinitionTestTag(id, "release", true),
			*tagDefinitionTestTag(uuid.New(), "retired", false),
		}, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, scope.String(), model.ID.ValueString())
	var items []tagDefinitionItemModel
	require.False(t, model.Tags.ElementsAs(context.Background(), &items, false).HasError())
	require.Len(t, items, 2)
	assert.Equal(t, id.String(), items[0].ID.ValueString())
	assert.Equal(t, "release", items[0].Name.ValueString())
	assert.True(t, items[0].Active.ValueBool())
	assert.False(t, items[1].Active.ValueBool())
}

func TestTagDefinitionsDataSource_InactiveAreExcludedUnlessAsked(t *testing.T) {
	t.Parallel()
	scope := uuid.New()
	resp, model := tagDefinitionsRead(t, scope.String(), nil, func(m *azdosdkmocks.MockTaggingClient) {
		m.EXPECT().ListTags(gomock.Any(), scope, false).Return(nil, nil)
	})

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, model.Tags.Elements())
	assert.False(t, model.Tags.IsNull(), "no definitions is an empty list, never null")
}

func TestTagDefinitionsDataSource_ServiceErrorIsReturned(t *testing.T) {
	t.Parallel()
	scope := uuid.New()
	resp, _ := tagDefinitionsRead(t, scope.String(), nil, func(m *azdosdkmocks.MockTaggingClient) {
		m.EXPECT().ListTags(gomock.Any(), scope, false).Return(nil, errors.New("boom"))
	})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestTagDefinitionsDataSource_ProjectIDMustBeAUUID(t *testing.T) {
	t.Parallel()
	resp := &datasource.SchemaResponse{}
	NewTagDefinitionsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	attr := resp.Schema.Attributes["project_id"]
	assert.True(t, attr.IsRequired())
	assert.True(t, tagDefinitionUUIDPattern.MatchString(uuid.NewString()))
	assert.False(t, tagDefinitionUUIDPattern.MatchString("my-project"))
}
