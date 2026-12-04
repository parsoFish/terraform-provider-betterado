//go:build all || workitemtracking

package workitemtracking

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witcoloricon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// witColorIconFake is a witcoloricon.Client answering fixed values.
type witColorIconFake struct {
	icons        *[]workitemtracking.WorkItemTypeColorAndIcon
	colors       *[]workitemtracking.WorkItemTypeColor
	states       *workitemtracking.ProjectWorkItemStateColors
	iconsErr     error
	colorsErr    error
	statesErr    error
	askedProject []string
}

func (f *witColorIconFake) GetWorkItemTypeColorAndIcons(_ context.Context, args *witcoloricon.ProjectArgs) (*[]workitemtracking.WorkItemTypeColorAndIcon, error) {
	f.askedProject = append(f.askedProject, *args.ProjectName)
	return f.icons, f.iconsErr
}

func (f *witColorIconFake) GetWorkItemTypeColors(_ context.Context, _ *witcoloricon.ProjectArgs) (*[]workitemtracking.WorkItemTypeColor, error) {
	return f.colors, f.colorsErr
}

func (f *witColorIconFake) GetWorkItemStateColors(_ context.Context, _ *witcoloricon.ProjectArgs) (*workitemtracking.ProjectWorkItemStateColors, error) {
	return f.states, f.statesErr
}

func witColorIconHappyFake() *witColorIconFake {
	return &witColorIconFake{
		icons: &[]workitemtracking.WorkItemTypeColorAndIcon{
			{WorkItemTypeName: witTypeDSStrPtr("Bug"), Color: witTypeDSStrPtr("CC293D"), Icon: witTypeDSStrPtr("icon_insect")},
		},
		colors: &[]workitemtracking.WorkItemTypeColor{
			{WorkItemTypeName: witTypeDSStrPtr("Bug"), PrimaryColor: witTypeDSStrPtr("CC293D"), SecondaryColor: witTypeDSStrPtr("AA293D")},
		},
		states: &workitemtracking.ProjectWorkItemStateColors{
			ProjectName: witTypeDSStrPtr(witTypeDSProject),
			WorkItemTypeStateColors: &[]workitemtracking.WorkItemTypeStateColors{
				{
					WorkItemTypeName: witTypeDSStrPtr("Bug"),
					StateColors: &[]workitemtracking.WorkItemStateColor{
						{Name: witTypeDSStrPtr("New"), Color: witTypeDSStrPtr("b2b2b2"), Category: witTypeDSStrPtr("Proposed")},
					},
				},
				{WorkItemTypeName: witTypeDSStrPtr("Stateless")},
			},
		},
	}
}

func TestUnitWorkItemTypeColorsIconsDataSource_ReadsAllThreeLookups(t *testing.T) {
	fake := witColorIconHappyFake()
	ds := witTypeDSConfigured(t, NewWorkItemTypeColorsIconsDataSource(), &client.AggregatedClient{WitColorIconClient: fake})

	resp := witTypeDSRead(t, ds, map[string]string{"project_name": witTypeDSProject})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, []string{witTypeDSProject}, fake.askedProject)
	assert.Equal(t, witTypeDSProject, witTypeDSGet[string](t, resp, path.Root("id")))

	icon := path.Root("colors_and_icons").AtListIndex(0)
	assert.Equal(t, "Bug", witTypeDSGet[string](t, resp, icon.AtName("work_item_type_name")))
	assert.Equal(t, "CC293D", witTypeDSGet[string](t, resp, icon.AtName("color")))
	assert.Equal(t, "icon_insect", witTypeDSGet[string](t, resp, icon.AtName("icon")))

	color := path.Root("type_colors").AtListIndex(0)
	assert.Equal(t, "CC293D", witTypeDSGet[string](t, resp, color.AtName("primary_color")))
	assert.Equal(t, "AA293D", witTypeDSGet[string](t, resp, color.AtName("secondary_color")))

	bug := path.Root("state_colors").AtListIndex(0)
	assert.Equal(t, "Bug", witTypeDSGet[string](t, resp, bug.AtName("work_item_type_name")))
	state := bug.AtName("states").AtListIndex(0)
	assert.Equal(t, "New", witTypeDSGet[string](t, resp, state.AtName("name")))
	assert.Equal(t, "b2b2b2", witTypeDSGet[string](t, resp, state.AtName("color")))
	assert.Equal(t, "Proposed", witTypeDSGet[string](t, resp, state.AtName("category")))

	stateless := path.Root("state_colors").AtListIndex(1).AtName("states")
	assert.Empty(t, witTypeDSGet[types.List](t, resp, stateless).Elements(), "a type without states reads as an empty list")
}

func TestUnitWorkItemTypeColorsIconsDataSource_ReportsEachLookupError(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		mutate  func(*witColorIconFake)
		summary string
	}{
		"icons fail":     {func(f *witColorIconFake) { f.iconsErr = boom }, "Read error"},
		"colors fail":    {func(f *witColorIconFake) { f.colorsErr = boom }, "Read error"},
		"states fail":    {func(f *witColorIconFake) { f.statesErr = boom }, "Read error"},
		"project absent": {func(f *witColorIconFake) { f.iconsErr = witTypeDSNotFoundErr() }, "Not found"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := witColorIconHappyFake()
			tc.mutate(fake)
			ds := witTypeDSConfigured(t, NewWorkItemTypeColorsIconsDataSource(), &client.AggregatedClient{WitColorIconClient: fake})

			resp := witTypeDSRead(t, ds, map[string]string{"project_name": witTypeDSProject})
			assert.Equal(t, []string{tc.summary}, witTypeDSSummaries(resp))
		})
	}
}

func TestUnitWorkItemTypeColorsIconsDataSource_RequiresConfiguredClient(t *testing.T) {
	ds := NewWorkItemTypeColorsIconsDataSource()
	resp := witTypeDSRead(t, ds, map[string]string{"project_name": witTypeDSProject})
	assert.Equal(t, []string{"Client not configured"}, witTypeDSSummaries(resp))
}
