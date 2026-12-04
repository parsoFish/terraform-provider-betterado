//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"encoding/base64"
	"io"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const workItemTestOrgURL = "https://acme.visualstudio.com"

func workItemTestRel(rel, url string, attrs map[string]interface{}) workitemtracking.WorkItemRelation {
	r := workitemtracking.WorkItemRelation{Rel: converter.String(rel), Url: converter.String(url)}
	if attrs != nil {
		r.Attributes = &attrs
	}
	return r
}

func workItemTestRelationSet(els ...workItemRelationModel) types.Set {
	vals := make([]attr.Value, 0, len(els))
	for _, e := range els {
		vals = append(vals, types.ObjectValueMust(workItemRelationAttrTypes, map[string]attr.Value{
			"rel": e.Rel, "target": e.Target, "name": e.Name, "comment": e.Comment,
		}))
	}
	return types.SetValueMust(types.ObjectType{AttrTypes: workItemRelationAttrTypes}, vals)
}

func workItemTestAttachmentSet(els ...workItemAttachmentModel) types.Set {
	vals := make([]attr.Value, 0, len(els))
	for _, e := range els {
		vals = append(vals, types.ObjectValueMust(workItemAttachmentAttrTypes, map[string]attr.Value{
			"file_name": e.FileName, "content_base64": e.ContentBase64, "comment": e.Comment,
		}))
	}
	return types.SetValueMust(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}, vals)
}

func workItemTestRelationEl(rel, target string) workItemRelationModel {
	return workItemRelationModel{
		Rel: types.StringValue(rel), Target: types.StringValue(target),
		Name: types.StringNull(), Comment: types.StringNull(),
	}
}

func TestWorkItemIDFromURL(t *testing.T) {
	assert.Equal(t, "42", workItemIDFromURL("https://dev.azure.com/o/p/_apis/wit/workItems/42"))
	assert.Equal(t, "42", workItemIDFromURL("https://dev.azure.com/o/_apis/wit/workitems/42/"))
	assert.Equal(t, "", workItemIDFromURL("https://example.com/page"))
	assert.Equal(t, "", workItemIDFromURL("vstfs:///Git/Ref/x"))
}

func TestWorkItemFlattenManagedRelations_onlyDeclaredLinksAreRead(t *testing.T) {
	prior := workItemTestRelationSet(workItemTestRelationEl("System.LinkTypes.Related", "11"))
	rels := []workitemtracking.WorkItemRelation{
		workItemTestRel("System.LinkTypes.Hierarchy-Forward", "https://x/_apis/wit/workItems/99", nil),
		workItemTestRel("System.LinkTypes.Related", "https://x/_apis/wit/workItems/11", map[string]interface{}{"comment": "why", "name": "Related"}),
		workItemTestRel("Hyperlink", "https://example.com", nil),
	}
	got := workItemRelationElements(workItemFlattenManagedRelations(prior, rels))
	require.Len(t, got, 1)
	assert.Equal(t, "11", got[0].Target.ValueString())
	assert.Equal(t, "why", got[0].Comment.ValueString(), "a comment edited outside shows as drift")
	assert.True(t, got[0].Name.IsNull(), "the name the service adds is not read back")
}

func TestWorkItemFlattenManagedRelations_deletedOutsideDropsOut(t *testing.T) {
	prior := workItemTestRelationSet(workItemTestRelationEl("Hyperlink", "https://example.com"))
	got := workItemFlattenManagedRelations(prior, nil)
	assert.False(t, got.IsNull())
	assert.Empty(t, got.Elements())
}

func TestWorkItemFlattenManagedRelations_unmanagedStaysNull(t *testing.T) {
	prior := types.SetNull(types.ObjectType{AttrTypes: workItemRelationAttrTypes})
	rels := []workitemtracking.WorkItemRelation{workItemTestRel("Hyperlink", "https://example.com", nil)}
	assert.True(t, workItemFlattenManagedRelations(prior, rels).IsNull())
	assert.True(t, workItemFlattenManagedAttachments(types.SetNull(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}), rels).IsNull())
}

func TestWorkItemParentFromRelations(t *testing.T) {
	id, ok := workItemParentFromRelations([]workitemtracking.WorkItemRelation{
		workItemTestRel("System.LinkTypes.Related", "https://x/_apis/wit/workItems/3", nil),
		workItemTestRel("System.LinkTypes.Hierarchy-Reverse", "https://x/p/_apis/wit/workItems/8", nil),
	})
	assert.True(t, ok)
	assert.Equal(t, int64(8), id)
	_, ok = workItemParentFromRelations(nil)
	assert.False(t, ok)
}

// Removals shift the indexes after them, so they are emitted highest first.
func TestWorkItemPlanRelations_removalsAreEmittedHighestIndexFirst(t *testing.T) {
	current := []workitemtracking.WorkItemRelation{
		workItemTestRel("System.LinkTypes.Related", "https://x/_apis/wit/workItems/1", nil),
		workItemTestRel("System.LinkTypes.Hierarchy-Reverse", "https://x/_apis/wit/workItems/50", nil),
		workItemTestRel("System.LinkTypes.Related", "https://x/_apis/wit/workItems/2", nil),
		workItemTestRel("System.LinkTypes.Related", "https://x/_apis/wit/workItems/3", nil),
	}
	prior := workItemTestRelationSet(
		workItemTestRelationEl("System.LinkTypes.Related", "1"),
		workItemTestRelationEl("System.LinkTypes.Related", "3"),
	)
	plan := workItemTestRelationSet(workItemTestRelationEl("System.LinkTypes.Related", "2"))

	p := &workItemRelationPatch{}
	workItemPlanRelations(p, workItemTestOrgURL, plan, prior, current)
	// parent changes too: 50 -> none.
	stateModel, planModel := workItemNullModel(), workItemNullModel()
	stateModel.ParentID = types.Int64Value(50)
	workItemPlanParentLinks(p, workItemTestOrgURL, &planModel, &stateModel, current)

	assert.Equal(t, []string{
		"remove /relations/3",
		"remove /relations/1",
		"remove /relations/0",
	}, workItemOpSummary(p.operations()[:3]))
	// 2 is already on the service: it is not added a second time.
	assert.Len(t, p.operations(), 3)
}

func TestWorkItemPlanRelations_addsUseTheOrganizationURLAndAttributes(t *testing.T) {
	plan := workItemTestRelationSet(
		workItemRelationModel{Rel: types.StringValue("System.LinkTypes.Related"), Target: types.StringValue("7"), Name: types.StringNull(), Comment: types.StringValue("c")},
		workItemRelationModel{Rel: types.StringValue("Hyperlink"), Target: types.StringValue("https://example.com/x"), Name: types.StringNull(), Comment: types.StringNull()},
	)
	p := &workItemRelationPatch{}
	workItemPlanRelations(p, workItemTestOrgURL, plan, types.SetNull(types.ObjectType{AttrTypes: workItemRelationAttrTypes}), nil)
	ops := p.operations()
	require.Len(t, ops, 2)
	values := map[string]map[string]interface{}{}
	for _, op := range ops {
		v := op.Value.(map[string]interface{})
		values[v["rel"].(string)] = v
	}
	assert.Equal(t, "https://acme.visualstudio.com/_apis/wit/workItems/7", values["System.LinkTypes.Related"]["url"])
	assert.Equal(t, map[string]interface{}{"comment": "c"}, values["System.LinkTypes.Related"]["attributes"])
	assert.Equal(t, "https://example.com/x", values["Hyperlink"]["url"])
	assert.NotContains(t, values["Hyperlink"], "attributes")
}

func TestWorkItemPlanRelations_unmanagedLeavesLinksAlone(t *testing.T) {
	current := []workitemtracking.WorkItemRelation{workItemTestRel("Hyperlink", "https://example.com", nil)}
	p := &workItemRelationPatch{}
	workItemPlanRelations(p, workItemTestOrgURL, types.SetNull(types.ObjectType{AttrTypes: workItemRelationAttrTypes}),
		workItemTestRelationSet(workItemTestRelationEl("Hyperlink", "https://example.com")), current)
	assert.Empty(t, p.operations())
}

func TestWorkItemPlanRelations_changedCommentRemovesAndReAdds(t *testing.T) {
	current := []workitemtracking.WorkItemRelation{
		workItemTestRel("Hyperlink", "https://example.com", map[string]interface{}{"comment": "old"}),
	}
	old := workItemRelationModel{Rel: types.StringValue("Hyperlink"), Target: types.StringValue("https://example.com"), Name: types.StringNull(), Comment: types.StringValue("old")}
	updated := old
	updated.Comment = types.StringValue("new")
	p := &workItemRelationPatch{}
	workItemPlanRelations(p, workItemTestOrgURL, workItemTestRelationSet(updated), workItemTestRelationSet(old), current)
	ops := p.operations()
	require.Len(t, ops, 2)
	assert.Equal(t, "/relations/0", *ops[0].Path)
	assert.Equal(t, "/relations/-", *ops[1].Path)
}

func TestWorkItemPlanParentLinks(t *testing.T) {
	current := []workitemtracking.WorkItemRelation{
		workItemTestRel("System.LinkTypes.Hierarchy-Reverse", "https://x/_apis/wit/workItems/5", nil),
	}
	prior, plan := workItemNullModel(), workItemNullModel()
	prior.ParentID = types.Int64Value(5)
	plan.ParentID = types.Int64Value(6)

	p := &workItemRelationPatch{}
	workItemPlanParentLinks(p, workItemTestOrgURL, &plan, &prior, current)
	assert.Equal(t, []string{"remove /relations/0", "add /relations/-=<obj>"}, workItemOpSummary(p.operations()))
	assert.Equal(t, "https://acme.visualstudio.com/_apis/wit/workItems/6", p.operations()[1].Value.(map[string]interface{})["url"])

	same := &workItemRelationPatch{}
	plan.ParentID = types.Int64Value(5)
	workItemPlanParentLinks(same, workItemTestOrgURL, &plan, &prior, current)
	assert.Empty(t, same.operations())
}

func TestWorkItemPlanAttachments_uploadsAndLinks(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkitemtrackingClient(ctrl)
	clients := &client.AggregatedClient{WorkItemTrackingClient: mock, Ctx: context.Background()}
	content := base64.StdEncoding.EncodeToString([]byte("hello"))

	mock.EXPECT().CreateAttachment(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtracking.CreateAttachmentArgs) (*workitemtracking.AttachmentReference, error) {
			body, err := io.ReadAll(args.UploadStream)
			require.NoError(t, err)
			assert.Equal(t, "hello", string(body))
			assert.Equal(t, "a.txt", *args.FileName)
			return &workitemtracking.AttachmentReference{Url: converter.String("https://x/_apis/wit/attachments/abc")}, nil
		},
	)

	plan := workItemTestAttachmentSet(workItemAttachmentModel{
		FileName: types.StringValue("a.txt"), ContentBase64: types.StringValue(content), Comment: types.StringValue("doc"),
	})
	p := &workItemRelationPatch{}
	require.NoError(t, workItemPlanAttachments(context.Background(), clients, p, "proj", plan, types.SetNull(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}), nil))
	ops := p.operations()
	require.Len(t, ops, 1)
	v := ops[0].Value.(map[string]interface{})
	assert.Equal(t, "AttachedFile", v["rel"])
	assert.Equal(t, "https://x/_apis/wit/attachments/abc", v["url"])
	assert.Equal(t, map[string]interface{}{"comment": "doc"}, v["attributes"])
}

func TestWorkItemPlanAttachments_removedFileUnlinksByName(t *testing.T) {
	ctrl := gomock.NewController(t)
	clients := &client.AggregatedClient{WorkItemTrackingClient: azdosdkmocks.NewMockWorkitemtrackingClient(ctrl), Ctx: context.Background()}
	current := []workitemtracking.WorkItemRelation{
		workItemTestRel("Hyperlink", "https://example.com", nil),
		workItemTestRel("AttachedFile", "https://x/_apis/wit/attachments/abc", map[string]interface{}{"name": "a.txt"}),
	}
	prior := workItemTestAttachmentSet(workItemAttachmentModel{
		FileName: types.StringValue("a.txt"), ContentBase64: types.StringValue("aGk="), Comment: types.StringNull(),
	})
	p := &workItemRelationPatch{}
	require.NoError(t, workItemPlanAttachments(context.Background(), clients, p, "proj",
		types.SetValueMust(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}, []attr.Value{}), prior, current))
	assert.Equal(t, []string{"remove /relations/1"}, workItemOpSummary(p.operations()))
}

func TestWorkItemPlanAttachments_invalidBase64IsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	clients := &client.AggregatedClient{WorkItemTrackingClient: azdosdkmocks.NewMockWorkitemtrackingClient(ctrl), Ctx: context.Background()}
	plan := workItemTestAttachmentSet(workItemAttachmentModel{
		FileName: types.StringValue("a.txt"), ContentBase64: types.StringValue("***"), Comment: types.StringNull(),
	})
	err := workItemPlanAttachments(context.Background(), clients, &workItemRelationPatch{}, "proj", plan,
		types.SetNull(types.ObjectType{AttrTypes: workItemAttachmentAttrTypes}), nil)
	require.Error(t, err)
}

func TestWorkItemFlattenManagedAttachments_matchesByName(t *testing.T) {
	prior := workItemTestAttachmentSet(
		workItemAttachmentModel{FileName: types.StringValue("a.txt"), ContentBase64: types.StringValue("aGk="), Comment: types.StringNull()},
		workItemAttachmentModel{FileName: types.StringValue("gone.txt"), ContentBase64: types.StringValue("aGk="), Comment: types.StringNull()},
	)
	rels := []workitemtracking.WorkItemRelation{
		workItemTestRel("AttachedFile", "https://x/_apis/wit/attachments/abc", map[string]interface{}{"name": "a.txt", "comment": "c"}),
	}
	got := workItemAttachmentElements(workItemFlattenManagedAttachments(prior, rels))
	require.Len(t, got, 1)
	assert.Equal(t, "a.txt", got[0].FileName.ValueString())
	assert.Equal(t, "aGk=", got[0].ContentBase64.ValueString(), "content is kept as declared, never downloaded")
	assert.Equal(t, "c", got[0].Comment.ValueString())
}
