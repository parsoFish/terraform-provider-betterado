//go:build all || workitemtracking

package workitemtracking

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestWorkItemArtifactLinkTypesDataSource_Read(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetWorkArtifactLinkTypes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkArtifactLink{
		{LinkType: converter.String("Fixed in Commit"), ArtifactType: converter.String("Commit"), ToolType: converter.String("Git")},
		{LinkType: converter.String("Wiki Page"), ArtifactType: converter.String("WikiPage"), ToolType: converter.String("Wiki")},
	}, nil)

	var got workItemArtifactLinkTypesModel
	resp := witMiscTestDataSourceRead(t, &WorkItemArtifactLinkTypesDataSource{client: c}, workItemArtifactLinkTypesModel{
		ID: types.StringNull(), LinkTypes: types.ListNull(types.ObjectType{AttrTypes: workItemArtifactLinkTypeAttrTypes}),
	}, &got)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, workItemArtifactLinkTypesID, got.ID.ValueString())
	require.Len(t, got.LinkTypes.Elements(), 2)
	first := got.LinkTypes.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, map[string]attr.Value{
		"link_type": types.StringValue("Fixed in Commit"), "artifact_type": types.StringValue("Commit"), "tool_type": types.StringValue("Git"),
	}, first)
}

func TestWorkItemArtifactLinkTypesDataSource_EmptyAndError(t *testing.T) {
	c, mock := witMiscTestClient(t)
	mock.EXPECT().GetWorkArtifactLinkTypes(gomock.Any(), gomock.Any()).Return(&[]workitemtracking.WorkArtifactLink{}, nil)
	mock.EXPECT().GetWorkArtifactLinkTypes(gomock.Any(), gomock.Any()).Return(nil, witMiscTestServerError())

	empty := workItemArtifactLinkTypesModel{ID: types.StringNull(), LinkTypes: types.ListNull(types.ObjectType{AttrTypes: workItemArtifactLinkTypeAttrTypes})}
	var got workItemArtifactLinkTypesModel
	resp := witMiscTestDataSourceRead(t, &WorkItemArtifactLinkTypesDataSource{client: c}, empty, &got)
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, got.LinkTypes.IsNull())
	assert.Empty(t, got.LinkTypes.Elements())

	resp = witMiscTestDataSourceRead(t, &WorkItemArtifactLinkTypesDataSource{client: c}, empty, nil)
	assert.True(t, resp.Diagnostics.HasError())
}
