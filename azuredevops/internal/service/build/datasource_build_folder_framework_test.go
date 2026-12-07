//go:build all || resource_build_folder_framework

package build

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func buildFolderTestDataSource(t *testing.T) (*BuildFolderDataSource, *azdosdkmocks.MockBuildClient, dsschema.Schema) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockBuildClient(ctrl)
	d := &BuildFolderDataSource{client: &client.AggregatedClient{BuildClient: mock, Ctx: context.Background()}}
	var sr datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "schema: %v", sr.Diagnostics)
	return d, mock, sr.Schema
}

func buildFolderDataSourceConfig(t *testing.T, sch dsschema.Schema) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	model := buildFolderDataSourceModel{
		ID:              types.StringNull(),
		ProjectID:       types.StringValue(buildFolderTestProject),
		Path:            types.StringValue(buildFolderTestPath),
		Description:     types.StringNull(),
		CreatedBy:       types.ObjectNull(buildFolderIdentityAttrTypes),
		CreatedOn:       types.StringNull(),
		LastChangedBy:   types.ObjectNull(buildFolderIdentityAttrTypes),
		LastChangedDate: types.StringNull(),
	}
	st := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
	require.False(t, st.Set(ctx, &model).HasError())
	return tfsdk.Config{Schema: sch, Raw: st.Raw}
}

func TestBuildFolderDataSource_Read(t *testing.T) {
	ctx := context.Background()
	d, mock, sch := buildFolderTestDataSource(t)
	child := buildFolderTestFolder(buildFolderTestPath+`\Child`, "child", 9, "someone")
	self := buildFolderTestFolder(buildFolderTestPath, "the folder", 5, "editor")
	mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{child, self}, nil)

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: buildFolderDataSourceConfig(t, sch)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got buildFolderDataSourceModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, buildFolderID(buildFolderTestProject, buildFolderTestPath), got.ID.ValueString())
	assert.Equal(t, "the folder", got.Description.ValueString())
	assert.Equal(t, "creator", buildFolderIdentityName(t, got.CreatedBy))
	assert.Equal(t, "editor", buildFolderIdentityName(t, got.LastChangedBy))
	assert.Equal(t, "2026-12-01T10:05:00Z", got.LastChangedDate.ValueString())
}

func TestBuildFolderDataSource_Read_notFoundIsAnError(t *testing.T) {
	ctx := context.Background()
	d, mock, sch := buildFolderTestDataSource(t)
	mock.EXPECT().GetFolders(gomock.Any(), gomock.Any()).Return(&[]build.Folder{}, nil)

	resp := datasource.ReadResponse{State: tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: buildFolderDataSourceConfig(t, sch)}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
}
