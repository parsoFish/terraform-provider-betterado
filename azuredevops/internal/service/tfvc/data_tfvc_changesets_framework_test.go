//go:build all || tfvc

package tfvc

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func tfvcChangesetsTestConfig() tfvcChangesetsModel {
	return tfvcChangesetsModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), ItemPath: types.StringNull(), Author: types.StringNull(),
		FromDate: types.StringNull(), ToDate: types.StringNull(), FromID: types.Int64Null(), ToID: types.Int64Null(),
		FollowRenames: types.BoolNull(), ChangesetIDs: types.ListNull(types.Int64Type), Order: types.StringNull(),
		MaxResults: types.Int64Null(), MaxCommentLength: types.Int64Null(),
		Changesets: types.ListNull(types.ObjectType{AttrTypes: tfvcChangesetAttrTypes}),
	}
}

func tfvcChangesetsTestAPI(id int) git.TfvcChangesetRef {
	return git.TfvcChangesetRef{
		ChangesetId: &id, Comment: converter.String("a comment"), CommentTruncated: converter.Bool(false),
		CreatedDate: tfvcTestTime(), Author: tfvcTestIdentity("Ann"), CheckedInBy: tfvcTestIdentity("Bob"),
	}
}

func TestTfvcChangesetsDataSource_searchesTheChangesets(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	var sent tfvc.GetChangesetsArgs
	tfvcMock.EXPECT().GetChangesets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetChangesetsArgs) (*[]git.TfvcChangesetRef, error) {
			sent = args
			return &[]git.TfvcChangesetRef{tfvcChangesetsTestAPI(7)}, nil
		},
	)

	cfg := tfvcChangesetsTestConfig()
	cfg.ProjectID = types.StringValue(tfvcTestProject)
	cfg.ItemPath = types.StringValue("$/Contoso Web/src")
	cfg.Author = types.StringValue("Ann")
	cfg.FromDate = types.StringValue("2026-01-01T00:00:00Z")
	cfg.ToDate = types.StringValue("2026-02-01T00:00:00Z")
	cfg.FromID = types.Int64Value(3)
	cfg.ToID = types.Int64Value(9)
	cfg.FollowRenames = types.BoolValue(true)
	cfg.Order = types.StringValue("asc")
	cfg.MaxCommentLength = types.Int64Value(50)
	resp, got := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, tfvcTestProject, *sent.Project)
	assert.Equal(t, 0, *sent.Skip)
	assert.Equal(t, tfvcPageSize, *sent.Top)
	assert.Equal(t, "id asc", *sent.Orderby)
	assert.Equal(t, 50, *sent.MaxCommentLength)
	assert.Equal(t, "$/Contoso Web/src", *sent.SearchCriteria.ItemPath)
	assert.Equal(t, "Ann", *sent.SearchCriteria.Author)
	assert.Equal(t, "2026-01-01T00:00:00Z", *sent.SearchCriteria.FromDate)
	assert.Equal(t, "2026-02-01T00:00:00Z", *sent.SearchCriteria.ToDate)
	assert.Equal(t, 3, *sent.SearchCriteria.FromId)
	assert.Equal(t, 9, *sent.SearchCriteria.ToId)
	assert.True(t, *sent.SearchCriteria.FollowRenames)

	assert.Equal(t, tfvcTestProject+"/changesets", got.ID.ValueString())
	items := got.Changesets.Elements()
	require.Len(t, items, 1)
	a := items[0].(types.Object).Attributes()
	assert.Equal(t, int64(7), a["changeset_id"].(types.Int64).ValueInt64())
	assert.Equal(t, "a comment", a["comment"].(types.String).ValueString())
	assert.False(t, a["comment_truncated"].(types.Bool).ValueBool())
	assert.Equal(t, "2026-01-02T03:04:05Z", a["created_date"].(types.String).ValueString())
	assert.Equal(t, "Ann", a["author"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "Bob", a["checked_in_by"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
}

func TestTfvcChangesetsDataSource_withoutAProjectReadsTheOrganisation(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetChangesets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetChangesetsArgs) (*[]git.TfvcChangesetRef, error) {
			assert.Nil(t, args.Project)
			assert.Equal(t, "id desc", *args.Orderby)
			return &[]git.TfvcChangesetRef{tfvcChangesetsTestAPI(1)}, nil
		},
	)
	resp, got := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcMock, tfvcChangesetsTestConfig())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "changesets", got.ID.ValueString())
	assert.Len(t, got.Changesets.Elements(), 1)
}

func TestTfvcChangesetsDataSource_pagesUntilTheLimit(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	page := func(from, n int) *[]git.TfvcChangesetRef {
		out := make([]git.TfvcChangesetRef, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, tfvcChangesetsTestAPI(from-i))
		}
		return &out
	}
	gomock.InOrder(
		tfvcMock.EXPECT().GetChangesets(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args tfvc.GetChangesetsArgs) (*[]git.TfvcChangesetRef, error) {
				assert.Equal(t, 0, *args.Skip)
				assert.Equal(t, 100, *args.Top)
				return page(500, 100), nil
			},
		),
		tfvcMock.EXPECT().GetChangesets(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ interface{}, args tfvc.GetChangesetsArgs) (*[]git.TfvcChangesetRef, error) {
				assert.Equal(t, 100, *args.Skip)
				assert.Equal(t, 20, *args.Top)
				return page(400, 20), nil
			},
		),
	)
	cfg := tfvcChangesetsTestConfig()
	cfg.MaxResults = types.Int64Value(120)
	resp, got := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, got.Changesets.Elements(), 120)
}

func TestTfvcChangesetsDataSource_readsNamedChangesetsInOneRequest(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetBatchedChangesets(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ interface{}, args tfvc.GetBatchedChangesetsArgs) (*[]git.TfvcChangesetRef, error) {
			assert.Equal(t, []int{2, 5}, *args.ChangesetsRequestData.ChangesetIds)
			return &[]git.TfvcChangesetRef{tfvcChangesetsTestAPI(2), tfvcChangesetsTestAPI(5)}, nil
		},
	)
	cfg := tfvcChangesetsTestConfig()
	ids, diags := types.ListValueFrom(t.Context(), types.Int64Type, []int64{2, 5})
	require.False(t, diags.HasError())
	cfg.ChangesetIDs = ids
	resp, got := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcMock, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	items := got.Changesets.Elements()
	require.Len(t, items, 2)
	assert.Equal(t, int64(5), items[0].(types.Object).Attributes()["changeset_id"].(types.Int64).ValueInt64(), "newest first")
}

func TestTfvcChangesetsDataSource_refusesWhatCannotBeCombined(t *testing.T) {
	ids, _ := types.ListValueFrom(t.Context(), types.Int64Type, []int64{2})
	cases := map[string]func(*tfvcChangesetsModel){
		"author":      func(c *tfvcChangesetsModel) { c.Author = types.StringValue("Ann") },
		"max_results": func(c *tfvcChangesetsModel) { c.MaxResults = types.Int64Value(5) },
		"order":       func(c *tfvcChangesetsModel) { c.Order = types.StringValue("asc") },
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := tfvcChangesetsTestConfig()
			cfg.ChangesetIDs = ids
			set(&cfg)
			resp, _ := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcTestMock(t), cfg)
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), name)
		})
	}
}

func TestTfvcChangesetsDataSource_refusesABadTimeAndRange(t *testing.T) {
	cfg := tfvcChangesetsTestConfig()
	cfg.FromDate = types.StringValue("yesterday")
	resp, _ := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcTestMock(t), cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "RFC 3339")

	cfg = tfvcChangesetsTestConfig()
	cfg.FromID = types.Int64Value(9)
	cfg.ToID = types.Int64Value(3)
	resp, _ = tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcTestMock(t), cfg)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "from_id")
}

func TestTfvcChangesetsDataSource_aServiceErrorIsReturned(t *testing.T) {
	tfvcMock := tfvcTestMock(t)
	tfvcMock.EXPECT().GetChangesets(gomock.Any(), gomock.Any()).Return(nil, assert.AnError)
	resp, _ := tfvcTestRead(t, NewTfvcChangesetsDataSource(), tfvcMock, tfvcChangesetsTestConfig())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), assert.AnError.Error())
}
