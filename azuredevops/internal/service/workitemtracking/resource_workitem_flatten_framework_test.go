//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workItemDriftModel is a prior state that has a description, a parent and tracked
// additional fields, as Terraform would hold it before a refresh.
func workItemDriftModel() workItemModel {
	return workItemModel{
		ID:                   types.StringValue("7"),
		ProjectID:            types.StringValue("00000000-0000-0000-0000-000000000001"),
		Title:                types.StringValue("t"),
		Type:                 types.StringValue("Issue"),
		Description:          types.StringValue("old description"),
		ParentID:             types.Int64Value(5),
		AdditionalFieldsJSON: types.StringValue(`{"Microsoft.VSTS.Common.Risk":"3 - Low"}`),
		CustomFields:         types.MapNull(types.StringType),
		Tags:                 types.SetNull(types.StringType),
	}
}

// wit-155: keys that vanish from the response must clear the matching attributes.
func TestWorkItemFlatten_absentKeysClearDriftedAttributes(t *testing.T) {
	m := workItemDriftModel()
	fields := map[string]interface{}{
		"System.Title":        "t",
		"System.WorkItemType": "Issue",
	}
	diags := fwFlattenFields(context.Background(), &m, &fields)
	require.False(t, diags.HasError(), "%v", diags)

	assert.True(t, m.Description.IsNull(), "description removed in the portal must be cleared")
	assert.True(t, m.ParentID.IsNull(), "parent removed in the portal must be cleared")
	assert.Equal(t, "{}", m.AdditionalFieldsJSON.ValueString(), "tracked fields that vanished must show as drift")
}

// An explicitly empty description is never returned by the service; it must read back as "".
func TestWorkItemFlatten_emptyDescriptionStaysEmpty(t *testing.T) {
	m := workItemDriftModel()
	m.Description = types.StringValue("")
	fields := map[string]interface{}{"System.Title": "t"}
	diags := fwFlattenFields(context.Background(), &m, &fields)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "", m.Description.ValueString())
	assert.False(t, m.Description.IsNull())
}

func TestWorkItemFlatten_emptyAdditionalFieldsStayAsConfigured(t *testing.T) {
	for _, configured := range []string{"", "{}"} {
		m := workItemDriftModel()
		m.AdditionalFieldsJSON = types.StringValue(configured)
		fields := map[string]interface{}{"System.Title": "t"}
		diags := fwFlattenFields(context.Background(), &m, &fields)
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, configured, m.AdditionalFieldsJSON.ValueString(), "config %q", configured)
	}
}

func TestWorkItemFlatten_removedTagsClearPriorTags(t *testing.T) {
	m := workItemDriftModel()
	m.Tags = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("a")})
	fields := map[string]interface{}{"System.Title": "t"}
	diags := fwFlattenFields(context.Background(), &m, &fields)
	require.False(t, diags.HasError(), "%v", diags)
	assert.False(t, m.Tags.IsNull())
	assert.Empty(t, m.Tags.Elements())
}

func workItemFullBag() map[string]interface{} {
	identity := func(unique, display string) map[string]interface{} {
		return map[string]interface{}{"uniqueName": unique, "displayName": display, "id": "x"}
	}
	return map[string]interface{}{
		"System.Title":                          "t",
		"System.WorkItemType":                   "Issue",
		"System.State":                          "Active",
		"System.Reason":                         "Implementation started",
		"System.AssignedTo":                     identity("dev@example.com", "Dev Eloper"),
		"System.CreatedBy":                      identity("creator@example.com", "Creator"),
		"System.CreatedDate":                    "2026-01-02T03:04:05.06Z",
		"System.ChangedBy":                      identity("changer@example.com", "Changer"),
		"System.ChangedDate":                    "2026-02-02T03:04:05.06Z",
		"System.AuthorizedAs":                   identity("auth@example.com", "Auth"),
		"System.AuthorizedDate":                 "2026-03-02T03:04:05.06Z",
		"System.RevisedDate":                    "9999-01-01T00:00:00Z",
		"Microsoft.VSTS.Common.StateChangeDate": "2026-01-03T00:00:00Z",
		"System.TeamProject":                    "proj",
		"System.CommentCount":                   float64(3),
		"System.Watermark":                      float64(1234),
		"System.AreaId":                         float64(11),
		"System.IterationId":                    float64(12),
		"System.BoardColumn":                    "Doing",
		"System.BoardLane":                      "Default",
		"System.BoardColumnDone":                true,
		"System.Tags":                           "b; a",
		"Microsoft.VSTS.Common.Priority":        float64(2),
	}
}

// wit-001, 003-007, 008-011, 145-152
func TestWorkItemFlatten_exposesServerComputedFields(t *testing.T) {
	m := workItemNullModel()
	bag := workItemFullBag()
	diags := fwFlattenFields(context.Background(), &m, &bag)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "dev@example.com", m.AssignedTo.ValueString())
	assert.Equal(t, "Implementation started", m.Reason.ValueString())
	assert.Equal(t, "creator@example.com", m.CreatedBy.ValueString())
	assert.Equal(t, "2026-01-02T03:04:05.06Z", m.CreatedDate.ValueString())
	assert.Equal(t, "changer@example.com", m.ChangedBy.ValueString())
	assert.Equal(t, "2026-02-02T03:04:05.06Z", m.ChangedDate.ValueString())
	assert.Equal(t, "auth@example.com", m.AuthorizedAs.ValueString())
	assert.Equal(t, "2026-03-02T03:04:05.06Z", m.AuthorizedDate.ValueString())
	assert.Equal(t, "9999-01-01T00:00:00Z", m.RevisedDate.ValueString())
	assert.Equal(t, "2026-01-03T00:00:00Z", m.StateChangeDate.ValueString())
	assert.Equal(t, "proj", m.TeamProject.ValueString())
	assert.Equal(t, int64(3), m.CommentCount.ValueInt64())
	assert.Equal(t, int64(1234), m.Watermark.ValueInt64())
	assert.Equal(t, int64(11), m.AreaID.ValueInt64())
	assert.Equal(t, int64(12), m.IterationID.ValueInt64())
	assert.Equal(t, "Doing", m.BoardColumn.ValueString())
	assert.Equal(t, "Default", m.BoardLane.ValueString())
	assert.True(t, m.BoardColumnDone.ValueBool())
	assert.Len(t, m.Tags.Elements(), 2)
}

// wit-014
func TestWorkItemFlatten_fieldsMapHoldsTheWholeBag(t *testing.T) {
	m := workItemNullModel()
	bag := workItemFullBag()
	require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())

	fields := m.Fields.Elements()
	assert.Len(t, fields, len(bag))
	assert.Equal(t, types.StringValue("2"), fields["Microsoft.VSTS.Common.Priority"])
	assert.Equal(t, types.StringValue("dev@example.com"), fields["System.AssignedTo"])
	assert.Equal(t, types.StringValue("true"), fields["System.BoardColumnDone"])
}

func TestWorkItemFlatten_absentComputedFieldsAreNullNotUnknown(t *testing.T) {
	m := workItemNullModel()
	m.AssignedTo = types.StringUnknown()
	m.BoardColumnDone = types.BoolUnknown()
	bag := map[string]interface{}{"System.Title": "t"}
	require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())
	assert.True(t, m.AssignedTo.IsNull())
	assert.True(t, m.BoardColumnDone.IsNull())
	assert.False(t, m.Fields.IsNull())
}

// A configured spelling that names the returned identity is kept, and "" (unassigned) stays "".
func TestWorkItemFlatten_assignedToKeepsTheConfiguredSpelling(t *testing.T) {
	for _, configured := range []string{"DEV@example.com", "Dev Eloper", "Dev Eloper <dev@example.com>"} {
		m := workItemNullModel()
		m.AssignedTo = types.StringValue(configured)
		bag := workItemFullBag()
		require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())
		assert.Equal(t, configured, m.AssignedTo.ValueString())
	}
	m := workItemNullModel()
	m.AssignedTo = types.StringValue("other@example.com")
	bag := workItemFullBag()
	require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())
	assert.Equal(t, "dev@example.com", m.AssignedTo.ValueString(), "a different identity is drift")

	unassigned := workItemNullModel()
	unassigned.AssignedTo = types.StringValue("")
	bag = map[string]interface{}{"System.Title": "t"}
	require.False(t, fwFlattenFields(context.Background(), &unassigned, &bag).HasError())
	assert.Equal(t, "", unassigned.AssignedTo.ValueString())
	assert.False(t, unassigned.AssignedTo.IsNull())
}

func TestWorkItemFlatten_trackedFieldsOverlappingAMappedAttributeStillRoundTrip(t *testing.T) {
	m := workItemNullModel()
	m.AdditionalFieldsJSON = types.StringValue(`{"System.AssignedTo":"dev@example.com","Microsoft.VSTS.Common.Priority":2}`)
	bag := workItemFullBag()
	require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())
	assert.Equal(t, `{"System.AssignedTo":"dev@example.com","Microsoft.VSTS.Common.Priority":2}`, m.AdditionalFieldsJSON.ValueString(),
		"an identity the user wrote as a string must not turn into the service's object")
}

func TestWorkItemFlatten_additionalFieldsKeepTheirFormattingWhenSemanticallyEqual(t *testing.T) {
	m := workItemNullModel()
	configured := `{ "Microsoft.VSTS.Common.Priority": 2.0 }`
	m.AdditionalFieldsJSON = types.StringValue(configured)
	bag := workItemFullBag()
	require.False(t, fwFlattenFields(context.Background(), &m, &bag).HasError())
	assert.Equal(t, configured, m.AdditionalFieldsJSON.ValueString())
}

func TestWorkItemSplitTags(t *testing.T) {
	assert.Equal(t, []string{"a", "b c", "d"}, workItemSplitTags("a; b c;d ;; "))
	assert.Empty(t, workItemSplitTags(""))
}

// wit-013
func TestWorkItemFlattenCommentVersionRef(t *testing.T) {
	assert.True(t, workItemFlattenCommentVersionRef(nil).IsNull())

	id, version := 4, 2
	obj := workItemFlattenCommentVersionRef(&workitemtracking.WorkItemCommentVersionRef{
		CommentId: &id, Version: &version, Url: converter.String("https://x/comments/4"),
	})
	require.False(t, obj.IsNull())
	assert.Equal(t, types.Int64Value(4), obj.Attributes()["comment_id"])
	assert.Equal(t, types.Int64Value(2), obj.Attributes()["version"])
	assert.Equal(t, types.StringValue("https://x/comments/4"), obj.Attributes()["url"])
}

// wit-012, wit-017: the revision and the link attributes are read from the response.
func TestWorkItemApply_exposesRevisionAndLinkAttributes(t *testing.T) {
	m := workItemNullModel()
	rev := 6
	title := map[string]interface{}{"System.Title": "t"}
	rels := []workitemtracking.WorkItemRelation{
		workItemTestRel("Hyperlink", "https://example.com", map[string]interface{}{"comment": "c", "isLocked": false}),
	}
	diags := workItemApply(context.Background(), &m, &workitemtracking.WorkItem{Rev: &rev, Fields: &title, Relations: &rels})
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, int64(6), m.Rev.ValueInt64())
	require.Len(t, m.Relations.Elements(), 1)
	attrs := m.Relations.Elements()[0].(types.Object).Attributes()["attributes"].(types.Map).Elements()
	assert.Equal(t, types.StringValue("c"), attrs["comment"])
	assert.Equal(t, types.StringValue("false"), attrs["isLocked"])
}

// The hierarchy link is ground truth for parent_id.
func TestWorkItemApply_parentComesFromTheHierarchyLink(t *testing.T) {
	m := workItemNullModel()
	fields := map[string]interface{}{"System.Title": "t"}
	rels := []workitemtracking.WorkItemRelation{
		workItemTestRel("System.LinkTypes.Hierarchy-Reverse", "https://x/_apis/wit/workItems/9", nil),
	}
	require.False(t, workItemApply(context.Background(), &m, &workitemtracking.WorkItem{Fields: &fields, Relations: &rels}).HasError())
	assert.Equal(t, int64(9), m.ParentID.ValueInt64())
}
