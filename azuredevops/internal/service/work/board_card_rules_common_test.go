//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBoardCardRulesNormaliseFilter(t *testing.T) {
	same := [][2]string{
		{"[System.Tags] Contains 'urgent'", "[System.Tags] contains 'urgent'"},
		{"[System.State] = 'Active' AND [System.Title] Contains 'x'", "[System.State] = 'Active' and [System.Title] contains 'x'"},
		{"[System.Tags]   Contains\t'urgent'", "[System.Tags] contains 'urgent'"},
		{"  [System.Tags] contains 'a'  ", "[System.Tags] contains 'a'"},
		{"[System.Title] contains 'Foo Bar'", "[System.Title] CONTAINS 'Foo Bar'"},
	}
	for _, c := range same {
		assert.True(t, boardCardRulesSameFilter(c[0], c[1]), "%q should equal %q", c[0], c[1])
	}
	different := [][2]string{
		// Case inside a quoted value matters.
		{"[System.Tags] contains 'Urgent'", "[System.Tags] contains 'urgent'"},
		// So does white space inside a quoted value.
		{"[System.Title] contains 'Foo Bar'", "[System.Title] contains 'Foo  Bar'"},
		{"[System.Tags] contains 'a'", "[System.Tags] contains 'b'"},
		{"[System.State] = 'a'", "[System.State] <> 'a'"},
	}
	for _, c := range different {
		assert.False(t, boardCardRulesSameFilter(c[0], c[1]), "%q should differ from %q", c[0], c[1])
	}
}

func TestBoardCardRulesParseID(t *testing.T) {
	p, tm, b, err := boardCardRulesParseID("proj/team/Stories")
	require.NoError(t, err)
	assert.Equal(t, []string{"proj", "team", "Stories"}, []string{p, tm, b})
	assert.Equal(t, "proj/team/Stories", boardCardRulesID(p, tm, b))
	for _, bad := range []string{"", "a", "a/b", "a/b/c/d", "/b/c", "a//c", "a/b/"} {
		_, _, _, err := boardCardRulesParseID(bad)
		assert.Error(t, err, "id %q", bad)
	}
}

func TestBoardCardRulesExpand(t *testing.T) {
	ctx := context.Background()
	list, diags := types.ListValueFrom(ctx, boardCardRulesRuleObjectType, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "one", "[System.Tags] = 'a'", true, map[string]string{"title-color": "#111111"}),
		boardCardRulesTestPlannedRule("fill", "two", "", false, nil),
		boardCardRulesTestPlannedRule("tagStyle", "tag", "", true, map[string]string{"background-color": "#222222"}),
	})
	require.False(t, diags.HasError())

	got, diags := boardCardRulesExpand(ctx, list)
	require.False(t, diags.HasError(), "%v", diags)
	require.Len(t, got["fill"], 2)
	assert.Equal(t, "one", *got["fill"][0].Name)
	assert.Equal(t, "two", *got["fill"][1].Name)
	assert.Equal(t, "false", *got["fill"][1].IsEnabled)
	assert.Nil(t, got["fill"][1].Filter)
	require.NotNil(t, got["fill"][1].Settings, "a rule is always sent with a settings object")
	assert.Empty(t, *got["fill"][1].Settings)
	assert.Equal(t, "#111111", (*got["fill"][0].Settings)["title-color"])
	require.Len(t, got["tagStyle"], 1)
	assert.Nil(t, got["fill"][0].Clauses)

	none, diags := boardCardRulesExpand(ctx, types.ListNull(boardCardRulesRuleObjectType))
	require.False(t, diags.HasError())
	assert.Empty(t, none)
}

func TestBoardCardRulesFlatten_ImportOrdersKindsAlphabetically(t *testing.T) {
	ctx := context.Background()
	list, diags := boardCardRulesFlatten(ctx, boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"tagStyle": {boardCardRulesTestServerRule("t", "", "True", map[string]string{"background-color": "#ffffff"})},
		"fill":     {boardCardRulesTestServerRule("f", "", "True", map[string]string{"title-color": "#000000"})},
		"empty":    {},
	}), types.ListNull(boardCardRulesRuleObjectType))
	require.False(t, diags.HasError(), "%v", diags)
	var rules []boardCardRulesRuleModel
	require.False(t, list.ElementsAs(ctx, &rules, false).HasError())
	require.Len(t, rules, 2)
	assert.Equal(t, "fill", rules[0].Kind.ValueString())
	assert.Equal(t, "tagStyle", rules[1].Kind.ValueString())
	assert.True(t, rules[0].Filter.IsNull())
}

func TestBoardCardRulesFlatten_NilAnswerIsAnEmptyList(t *testing.T) {
	list, diags := boardCardRulesFlatten(context.Background(), nil, types.ListNull(boardCardRulesRuleObjectType))
	require.False(t, diags.HasError())
	assert.False(t, list.IsNull())
	assert.Empty(t, list.Elements())
}

func TestBoardCardRulesFlatten_NoSettingsIsNullUnlessTheStateHadEmpty(t *testing.T) {
	ctx := context.Background()
	answer := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {{Name: boardCardRulesTestPtr("a"), IsEnabled: boardCardRulesTestPtr("True")}},
	})
	list, _ := boardCardRulesFlatten(ctx, answer, types.ListNull(boardCardRulesRuleObjectType))
	var rules []boardCardRulesRuleModel
	require.False(t, list.ElementsAs(ctx, &rules, false).HasError())
	assert.True(t, rules[0].Settings.IsNull())
}

func boardCardRulesTestPtr(s string) *string { return &s }

func TestBoardCardRulesSettled(t *testing.T) {
	want := map[string][]adowork.Rule{
		"fill":     {{Name: boardCardRulesTestPtr("a"), IsEnabled: boardCardRulesTestPtr("true")}},
		"tagStyle": {},
	}
	same := boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {{Name: boardCardRulesTestPtr("a"), IsEnabled: boardCardRulesTestPtr("True")}},
	})
	assert.True(t, boardCardRulesSettled(want, same))
	assert.False(t, boardCardRulesSettled(want, nil))
	assert.False(t, boardCardRulesSettled(want, boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {{Name: boardCardRulesTestPtr("b"), IsEnabled: boardCardRulesTestPtr("True")}},
	})))
	assert.False(t, boardCardRulesSettled(want, boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill": {{Name: boardCardRulesTestPtr("a"), IsEnabled: boardCardRulesTestPtr("False")}},
	})))
	assert.False(t, boardCardRulesSettled(want, boardCardRulesTestServerAnswer(map[string][]adowork.Rule{
		"fill":     {{Name: boardCardRulesTestPtr("a"), IsEnabled: boardCardRulesTestPtr("True")}},
		"tagStyle": {{Name: boardCardRulesTestPtr("x"), IsEnabled: boardCardRulesTestPtr("True")}},
	})))
	assert.True(t, boardCardRulesSettled(map[string][]adowork.Rule{"fill": {}}, nil))
}

func boardCardRulesTestValidateList(t *testing.T, v validator.List, rules []boardCardRulesRuleModel) *validator.ListResponse {
	t.Helper()
	list, diags := types.ListValueFrom(context.Background(), boardCardRulesRuleObjectType, rules)
	require.False(t, diags.HasError())
	resp := &validator.ListResponse{}
	v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: list}, resp)
	return resp
}

func TestBoardCardRulesKindsContiguousValidator(t *testing.T) {
	v := boardCardRulesKindsContiguousValidator{}
	rule := func(kind string) boardCardRulesRuleModel {
		return boardCardRulesTestPlannedRule(kind, "n", "", true, map[string]string{"title-color": "#000000"})
	}
	accepted := [][]boardCardRulesRuleModel{
		{},
		{rule("fill")},
		{rule("fill"), rule("fill"), rule("tagStyle")},
		{rule("tagStyle"), rule("fill"), rule("fill")},
		{rule("tagStyle"), rule("tagStyle")},
	}
	for i, c := range accepted {
		assert.False(t, boardCardRulesTestValidateList(t, v, c).Diagnostics.HasError(), "accepted case %d", i)
	}
	rejected := [][]boardCardRulesRuleModel{
		{rule("fill"), rule("tagStyle"), rule("fill")},
		{rule("tagStyle"), rule("fill"), rule("fill"), rule("tagStyle")},
	}
	for i, c := range rejected {
		assert.True(t, boardCardRulesTestValidateList(t, v, c).Diagnostics.HasError(), "rejected case %d", i)
	}

	// Null and unknown lists are left to later validation.
	for _, l := range []types.List{types.ListNull(boardCardRulesRuleObjectType), types.ListUnknown(boardCardRulesRuleObjectType)} {
		resp := &validator.ListResponse{}
		v.ValidateList(context.Background(), validator.ListRequest{ConfigValue: l}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

func TestBoardCardRulesTagStyleNoFilterValidator(t *testing.T) {
	v := boardCardRulesTagStyleNoFilterValidator{}
	settings := map[string]string{"title-color": "#000000"}
	assert.False(t, boardCardRulesTestValidateList(t, v, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("fill", "a", "[System.Tags] = 'x'", true, settings),
		boardCardRulesTestPlannedRule("tagStyle", "b", "", true, settings),
	}).Diagnostics.HasError())
	assert.True(t, boardCardRulesTestValidateList(t, v, []boardCardRulesRuleModel{
		boardCardRulesTestPlannedRule("tagStyle", "b", "[System.Tags] = 'x'", true, settings),
	}).Diagnostics.HasError())
}
