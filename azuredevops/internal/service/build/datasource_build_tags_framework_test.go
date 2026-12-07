//go:build all || build

package build

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func TestBuildTagsDataSource_Metadata(t *testing.T) {
	resp := &datasource.MetadataResponse{}
	NewBuildTagsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, resp)
	assert.Equal(t, "betterado_build_tags", resp.TypeName)
}

func TestBuildTagsDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	NewBuildTagsDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, resp.Schema.Attributes["project_id"].IsRequired())
	assert.True(t, resp.Schema.Attributes["tags"].IsComputed())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())
}

func TestBuildTagsDataSource_ReadListsTags(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetTags(gomock.Any(), build.GetTagsArgs{Project: converter.String("proj-1")}).
		Return(&[]string{"release", "nightly", "release"}, nil)

	ds := NewBuildTagsDataSource().(*BuildTagsDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{"project_id": buildListDSTestString("proj-1")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model buildTagsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, "proj-1", model.ID.ValueString())
	var tags []string
	require.False(t, model.Tags.ElementsAs(context.Background(), &tags, false).HasError())
	assert.ElementsMatch(t, []string{"release", "nightly"}, tags, "a set holds each tag once")
}

func TestBuildTagsDataSource_ReadEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, nil)

	ds := NewBuildTagsDataSource().(*BuildTagsDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var model buildTagsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Tags.IsNull(), "an empty project reports an empty set, not null")
	assert.Equal(t, 0, len(model.Tags.Elements()))
}

func TestBuildTagsDataSource_ReadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	bc := azdosdkmocks.NewMockBuildClient(ctrl)
	bc.EXPECT().GetTags(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	ds := NewBuildTagsDataSource().(*BuildTagsDataSource)
	ds.client = &client.AggregatedClient{BuildClient: bc, Ctx: context.Background()}
	resp := buildListDSTestRead(t, ds, map[string]tftypes.Value{"project_id": buildListDSTestString("p")})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}
