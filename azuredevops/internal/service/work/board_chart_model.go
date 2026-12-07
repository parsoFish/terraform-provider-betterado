package work

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// The keys of the settings map the service keeps for a board chart.
const (
	boardChartKeyStartDate = "startDate"
	boardChartKeyHideIn    = "hideIncomingColumn"
	boardChartKeyHideOut   = "hideOutgoingColumn"
)

var (
	boardChartUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// boardChartSegmentPattern keeps a board or chart name usable as one segment of the import id.
	boardChartSegmentPattern = regexp.MustCompile(`^[^/\s][^/]*$`)
)

// boardChartModel is the state of betterado_board_chart.
type boardChartModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	TeamID             types.String `tfsdk:"team_id"`
	Board              types.String `tfsdk:"board"`
	Name               types.String `tfsdk:"name"`
	StartDate          types.String `tfsdk:"start_date"`
	HideIncomingColumn types.Bool   `tfsdk:"hide_incoming_column"`
	HideOutgoingColumn types.Bool   `tfsdk:"hide_outgoing_column"`
}

// boardChartSettings is the typed form of the chart's settings map.
type boardChartSettings struct {
	StartDate          *time.Time
	HideIncomingColumn bool
	HideOutgoingColumn bool
}

// boardChartDefaultSettings is what a chart holds until someone changes it, and
// what destroying the resource puts back.
func boardChartDefaultSettings() boardChartSettings { return boardChartSettings{} }

func boardChartResourceID(projectID, teamID, board, name string) string {
	return strings.Join([]string{projectID, teamID, board, name}, "/")
}

// boardChartParseImportID splits "<project_id>/<team_id>/<board>/<name>".
func boardChartParseImportID(id string) (projectID, teamID, board, name string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 4 {
		return "", "", "", "", fmt.Errorf("expected \"<project_id>/<team_id>/<board>/<chart name>\", got %q", id)
	}
	for i, label := range []string{"project_id", "team_id", "board", "chart name"} {
		if strings.TrimSpace(parts[i]) == "" {
			return "", "", "", "", fmt.Errorf("the %s part of %q is empty", label, id)
		}
	}
	if !boardChartUUIDPattern.MatchString(parts[0]) || !boardChartUUIDPattern.MatchString(parts[1]) {
		return "", "", "", "", fmt.Errorf("project_id and team_id in %q must be UUIDs", id)
	}
	return parts[0], parts[1], parts[2], parts[3], nil
}

// boardChartUTCTimestamp parses a timestamp in the one form the provider accepts and
// reports: RFC 3339 in UTC, such as "2026-01-05T00:00:00Z".
func boardChartUTCTimestamp(value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil || t.UTC().Format(time.RFC3339) != value {
		return time.Time{}, fmt.Errorf(`%q must be an RFC 3339 timestamp in UTC such as "2026-01-05T00:00:00Z"`, value)
	}
	return t, nil
}

// boardChartTimestampValidator rejects a string that is not a UTC RFC 3339 timestamp.
type boardChartTimestampValidator struct{}

func (boardChartTimestampValidator) Description(context.Context) string {
	return "value must be an RFC 3339 timestamp in UTC such as \"2026-01-05T00:00:00Z\""
}

func (v boardChartTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (boardChartTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := boardChartUTCTimestamp(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid timestamp", err.Error())
	}
}

// boardChartSettingsFromModel reads the settings the plan asks for.
func boardChartSettingsFromModel(m boardChartModel) (boardChartSettings, error) {
	out := boardChartSettings{
		HideIncomingColumn: m.HideIncomingColumn.ValueBool(),
		HideOutgoingColumn: m.HideOutgoingColumn.ValueBool(),
	}
	if !m.StartDate.IsNull() && !m.StartDate.IsUnknown() {
		t, err := boardChartUTCTimestamp(m.StartDate.ValueString())
		if err != nil {
			return boardChartSettings{}, fmt.Errorf("start_date: %w", err)
		}
		out.StartDate = &t
	}
	return out, nil
}

// boardChartSettingsFromAPI reads the settings map of a chart the service returned.
func boardChartSettingsFromAPI(chart *work.BoardChart) (boardChartSettings, error) {
	if chart == nil || chart.Settings == nil {
		return boardChartSettings{}, fmt.Errorf("the response carries no chart settings")
	}
	raw := *chart.Settings
	out := boardChartSettings{}
	for key, dst := range map[string]*bool{boardChartKeyHideIn: &out.HideIncomingColumn, boardChartKeyHideOut: &out.HideOutgoingColumn} {
		v, present := raw[key]
		if !present || v == nil {
			continue
		}
		b, ok := v.(bool)
		if !ok {
			return boardChartSettings{}, fmt.Errorf("chart setting %s is %T, want a boolean", key, v)
		}
		*dst = b
	}
	switch v := raw[boardChartKeyStartDate].(type) {
	case nil:
	case string:
		if v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return boardChartSettings{}, fmt.Errorf("chart setting %s %q is not RFC 3339: %w", boardChartKeyStartDate, v, err)
			}
			u := t.UTC()
			out.StartDate = &u
		}
	default:
		return boardChartSettings{}, fmt.Errorf("chart setting %s is %T, want a timestamp string", boardChartKeyStartDate, v)
	}
	return out, nil
}

// boardChartSettingsIfReadable is boardChartSettingsFromAPI for a caller that keeps waiting
// when the chart does not show its settings yet.
func boardChartSettingsIfReadable(chart *work.BoardChart) (boardChartSettings, bool) {
	s, err := boardChartSettingsFromAPI(chart)
	return s, err == nil
}

// patch is the chart the PATCH sends. Every key is sent, so a start date the
// configuration no longer sets is cleared.
func (s boardChartSettings) patch() *work.BoardChart {
	var start interface{}
	if s.StartDate != nil {
		start = s.StartDate.UTC().Format(time.RFC3339)
	}
	settings := map[string]interface{}{
		boardChartKeyStartDate: start,
		boardChartKeyHideIn:    s.HideIncomingColumn,
		boardChartKeyHideOut:   s.HideOutgoingColumn,
	}
	return &work.BoardChart{Settings: &settings}
}

func (s boardChartSettings) equal(o boardChartSettings) bool {
	if s.HideIncomingColumn != o.HideIncomingColumn || s.HideOutgoingColumn != o.HideOutgoingColumn {
		return false
	}
	if (s.StartDate == nil) != (o.StartDate == nil) {
		return false
	}
	return s.StartDate == nil || s.StartDate.Equal(*o.StartDate)
}

// boardChartApplySettings writes the settings into a model, leaving the identity as it is.
func boardChartApplySettings(m boardChartModel, s boardChartSettings) boardChartModel {
	out := m
	out.HideIncomingColumn = types.BoolValue(s.HideIncomingColumn)
	out.HideOutgoingColumn = types.BoolValue(s.HideOutgoingColumn)
	if s.StartDate == nil {
		out.StartDate = types.StringNull()
	} else {
		out.StartDate = types.StringValue(s.StartDate.UTC().Format(time.RFC3339))
	}
	return out
}
