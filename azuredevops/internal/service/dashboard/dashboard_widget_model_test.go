//go:build all || dashboard

package dashboard

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dashboardWidgetTestProject   = "11111111-1111-1111-1111-111111111111"
	dashboardWidgetTestTeam      = "22222222-2222-2222-2222-222222222222"
	dashboardWidgetTestDashboard = "33333333-3333-3333-3333-333333333333"
	dashboardWidgetTestID        = "44444444-4444-4444-4444-444444444444"
	dashboardWidgetTestMarkdown  = "ms.vss-dashboards-web.Microsoft.VisualStudioOnline.Dashboards.MarkdownWidget"
)

func TestUnitDashboardWidgetExpand_OmitsUnsetValues(t *testing.T) {
	w := dashboardWidgetExpand(&dashboardWidgetModel{
		Name:           types.StringValue("title"),
		ContributionID: types.StringValue(dashboardWidgetTestMarkdown),
		PositionRow:    types.Int64Unknown(),
		PositionColumn: types.Int64Null(),
		SizeRowSpan:    types.Int64Value(2),
		SizeColumnSpan: types.Int64Value(3),
		Settings:       types.StringUnknown(),
		ArtifactID:     types.StringNull(),
	})

	assert.Equal(t, "title", *w.Name)
	assert.Equal(t, dashboardWidgetTestMarkdown, *w.ContributionId)
	assert.Nil(t, w.Position, "an unplanned position is left to the service")
	assert.Equal(t, 2, *w.Size.RowSpan)
	assert.Equal(t, 3, *w.Size.ColumnSpan)
	assert.Nil(t, w.Settings)
	assert.Nil(t, w.SettingsVersion)
	assert.Nil(t, w.ArtifactId)
}

func TestUnitDashboardWidgetExpand_AllValues(t *testing.T) {
	w := dashboardWidgetExpand(&dashboardWidgetModel{
		Name:                 types.StringValue("title"),
		ContributionID:       types.StringValue(dashboardWidgetTestMarkdown),
		PositionRow:          types.Int64Value(4),
		PositionColumn:       types.Int64Value(5),
		SizeRowSpan:          types.Int64Value(2),
		SizeColumnSpan:       types.Int64Value(3),
		Settings:             types.StringValue(`{"a":1}`),
		SettingsVersionMajor: types.Int64Value(1),
		SettingsVersionMinor: types.Int64Value(2),
		SettingsVersionPatch: types.Int64Value(3),
		ArtifactID:           types.StringValue("artifact"),
	})

	assert.Equal(t, azdodashboard.WidgetPosition{Row: converter.Int(4), Column: converter.Int(5)}, *w.Position)
	assert.Equal(t, azdodashboard.SemanticVersion{Major: converter.Int(1), Minor: converter.Int(2), Patch: converter.Int(3)}, *w.SettingsVersion)
	assert.Equal(t, `{"a":1}`, *w.Settings)
	assert.Equal(t, "artifact", *w.ArtifactId)
}

func dashboardWidgetTestAPIWidget() *azdodashboard.Widget {
	id := converter.UUID(dashboardWidgetTestID)
	return &azdodashboard.Widget{
		Id:                                  id,
		Name:                                converter.String("title"),
		ContributionId:                      converter.String(dashboardWidgetTestMarkdown),
		Position:                            &azdodashboard.WidgetPosition{Row: converter.Int(2), Column: converter.Int(3)},
		Size:                                &azdodashboard.WidgetSize{RowSpan: converter.Int(1), ColumnSpan: converter.Int(4)},
		Settings:                            converter.String(`{"markdown":"x","b":[1,2]}`),
		SettingsVersion:                     &azdodashboard.SemanticVersion{Major: converter.Int(1), Minor: converter.Int(0), Patch: converter.Int(7)},
		ArtifactId:                          converter.String(""),
		IsNameConfigurable:                  converter.Bool(false),
		ConfigurationContributionId:         converter.String("cfg"),
		ConfigurationContributionRelativeId: converter.String("rel"),
		LoadingImageUrl:                     converter.String("https://example.invalid/loading.png"),
		TypeId:                              converter.String("legacy"),
		ETag:                                converter.String("5"),
		Dashboard:                           &azdodashboard.Dashboard{ETag: converter.String("9")},
	}
}

func TestUnitDashboardWidgetFlatten_AllValues(t *testing.T) {
	m := dashboardWidgetModel{ProjectID: types.StringValue(dashboardWidgetTestProject), TeamID: types.StringNull(), DashboardID: types.StringValue(dashboardWidgetTestDashboard)}
	dashboardWidgetFlatten(dashboardWidgetTestAPIWidget(), &m)

	assert.Equal(t, dashboardWidgetTestID, m.ID.ValueString())
	assert.Equal(t, "title", m.Name.ValueString())
	assert.Equal(t, dashboardWidgetTestMarkdown, m.ContributionID.ValueString())
	assert.EqualValues(t, 2, m.PositionRow.ValueInt64())
	assert.EqualValues(t, 3, m.PositionColumn.ValueInt64())
	assert.EqualValues(t, 1, m.SizeRowSpan.ValueInt64())
	assert.EqualValues(t, 4, m.SizeColumnSpan.ValueInt64())
	assert.Equal(t, `{"markdown":"x","b":[1,2]}`, m.Settings.ValueString())
	assert.EqualValues(t, 7, m.SettingsVersionPatch.ValueInt64())
	assert.Equal(t, "", m.ArtifactID.ValueString())
	assert.False(t, m.IsNameConfigurable.ValueBool())
	assert.Equal(t, "cfg", m.ConfigurationContributionID.ValueString())
	assert.Equal(t, "rel", m.ConfigurationContributionRelativeID.ValueString())
	assert.Equal(t, "https://example.invalid/loading.png", m.LoadingImageURL.ValueString())
	assert.Equal(t, "legacy", m.TypeID.ValueString())
	assert.Equal(t, "5", m.ETag.ValueString())
	assert.Equal(t, "9", m.DashboardETag.ValueString())
	// The route is never taken from the response.
	assert.Equal(t, dashboardWidgetTestProject, m.ProjectID.ValueString())
	assert.True(t, m.TeamID.IsNull())
}

func TestUnitDashboardWidgetFlatten_MissingFieldsAreNull(t *testing.T) {
	m := dashboardWidgetModel{
		Settings:    types.StringValue(`{"old":true}`),
		PositionRow: types.Int64Value(9),
		ETag:        types.StringValue("old"),
	}
	dashboardWidgetFlatten(&azdodashboard.Widget{Id: converter.UUID(dashboardWidgetTestID)}, &m)

	assert.True(t, m.Settings.IsNull())
	assert.True(t, m.PositionRow.IsNull())
	assert.True(t, m.ETag.IsNull())
	assert.True(t, m.DashboardETag.IsNull())
	assert.True(t, m.SettingsVersionMajor.IsNull())
}

func TestUnitDashboardWidgetFlatten_SettingsKeepConfiguredSpelling(t *testing.T) {
	configured := `{ "b": [1, 2], "markdown": "x" }`
	m := dashboardWidgetModel{Settings: types.StringValue(configured)}
	dashboardWidgetFlatten(dashboardWidgetTestAPIWidget(), &m)
	assert.Equal(t, configured, m.Settings.ValueString(), "an equivalent JSON document is not a change")

	m = dashboardWidgetModel{Settings: types.StringValue(`{"markdown":"other"}`)}
	dashboardWidgetFlatten(dashboardWidgetTestAPIWidget(), &m)
	assert.Equal(t, `{"markdown":"x","b":[1,2]}`, m.Settings.ValueString(), "a different document is a change")

	m = dashboardWidgetModel{Settings: types.StringUnknown()}
	dashboardWidgetFlatten(dashboardWidgetTestAPIWidget(), &m)
	assert.Equal(t, `{"markdown":"x","b":[1,2]}`, m.Settings.ValueString())
}

func TestUnitDashboardWidgetJSONEqual(t *testing.T) {
	assert.True(t, dashboardWidgetJSONEqual(`{"a":1,"b":2}`, "{\n \"b\": 2, \"a\": 1\n}"))
	assert.False(t, dashboardWidgetJSONEqual(`{"a":1}`, `{"a":2}`))
	assert.False(t, dashboardWidgetJSONEqual(`{"a":1}`, `not json`))
	assert.False(t, dashboardWidgetJSONEqual(`nope`, `{"a":1}`))
}

func TestUnitDashboardWidgetMismatch(t *testing.T) {
	want := dashboardWidgetExpand(&dashboardWidgetModel{
		Name:                 types.StringValue("title"),
		PositionRow:          types.Int64Value(2),
		PositionColumn:       types.Int64Value(3),
		SizeRowSpan:          types.Int64Value(1),
		SizeColumnSpan:       types.Int64Value(4),
		Settings:             types.StringValue(`{"b":[1,2],"markdown":"x"}`),
		SettingsVersionMajor: types.Int64Value(1),
		SettingsVersionPatch: types.Int64Value(7),
		ArtifactID:           types.StringValue(""),
	})

	assert.Equal(t, "", dashboardWidgetMismatch(dashboardWidgetTestAPIWidget(), want), "a read that shows the write")

	for name, mutate := range map[string]func(w *azdodashboard.Widget){
		"name":                   func(w *azdodashboard.Widget) { w.Name = converter.String("old") },
		"position_row":           func(w *azdodashboard.Widget) { w.Position.Row = converter.Int(1) },
		"position_column":        func(w *azdodashboard.Widget) { w.Position = &azdodashboard.WidgetPosition{Row: converter.Int(2)} },
		"size_row_span":          func(w *azdodashboard.Widget) { w.Size.RowSpan = converter.Int(5) },
		"size_column_span":       func(w *azdodashboard.Widget) { w.Size.ColumnSpan = converter.Int(9) },
		"settings":               func(w *azdodashboard.Widget) { w.Settings = converter.String(`{"markdown":"old"}`) },
		"settings_version_major": func(w *azdodashboard.Widget) { w.SettingsVersion.Major = converter.Int(0) },
		"settings_version_patch": func(w *azdodashboard.Widget) { w.SettingsVersion.Patch = nil },
		"artifact_id":            func(w *azdodashboard.Widget) { w.ArtifactId = converter.String("other") },
	} {
		got := dashboardWidgetTestAPIWidget()
		mutate(got)
		assert.Equal(t, name, dashboardWidgetMismatch(got, want), "the stale read is detected by %s", name)
	}
}

func TestUnitDashboardWidgetValidators(t *testing.T) {
	check := func(v validator.String, value types.String) bool {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: value}, resp)
		return resp.Diagnostics.HasError()
	}

	assert.False(t, check(dashboardWidgetUUIDValidator(), types.StringValue(dashboardWidgetTestDashboard)))
	assert.True(t, check(dashboardWidgetUUIDValidator(), types.StringValue("not-a-uuid")))
	assert.True(t, check(dashboardWidgetUUIDValidator(), types.StringValue("")))

	assert.False(t, check(dashboardWidgetJSONValidator(), types.StringValue(`{"a":[1,2]}`)))
	assert.False(t, check(dashboardWidgetJSONValidator(), types.StringUnknown()))
	assert.False(t, check(dashboardWidgetJSONValidator(), types.StringNull()))
	assert.True(t, check(dashboardWidgetJSONValidator(), types.StringValue(`{"a":`)))
	assert.True(t, check(dashboardWidgetJSONValidator(), types.StringValue("")))
	assert.NotEmpty(t, dashboardWidgetJSONValidator().Description(context.Background()))
	assert.NotEmpty(t, dashboardWidgetJSONValidator().MarkdownDescription(context.Background()))
}

func TestUnitDashboardWidgetLock_SerialisesOneDashboard(t *testing.T) {
	var inside, overlaps atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := dashboardWidgetLock("lock-test-dashboard")
			if inside.Add(1) > 1 {
				overlaps.Add(1)
			}
			time.Sleep(5 * time.Millisecond)
			inside.Add(-1)
			unlock()
		}()
	}
	wg.Wait()
	assert.Zero(t, overlaps.Load(), "two writers held the dashboard at once")

	// Another dashboard is not held up by the first.
	unlockA := dashboardWidgetLock("lock-test-a")
	done := make(chan struct{})
	go func() {
		defer close(done)
		dashboardWidgetLock("lock-test-b")()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		require.Fail(t, "a lock on one dashboard blocked another")
	}
	unlockA()
}
