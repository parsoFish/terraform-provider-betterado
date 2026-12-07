package work

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// teamIterationUUIDPattern matches the canonical form of a UUID.
var teamIterationUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// teamIterationModel is the Terraform model of both betterado_team_iteration, the
// resource and the data source: they expose the same attributes.
type teamIterationModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	TeamID      types.String `tfsdk:"team_id"`
	IterationID types.String `tfsdk:"iteration_id"`
	Name        types.String `tfsdk:"name"`
	Path        types.String `tfsdk:"path"`
	StartDate   types.String `tfsdk:"start_date"`
	FinishDate  types.String `tfsdk:"finish_date"`
	TimeFrame   types.String `tfsdk:"time_frame"`
}

// teamIterationResourceID is the id of the resource:
// "<project_id>/<team_id>/<iteration_id>".
func teamIterationResourceID(projectID, teamID, iterationID string) string {
	return projectID + "/" + teamID + "/" + iterationID
}

// teamIterationParseImportID splits "<project_id>/<team_id>/<iteration_id>", all UUIDs.
func teamIterationParseImportID(id string) (projectID, teamID, iterationID string, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", "", "", fmt.Errorf("invalid import id %q: expected <project_id>/<team_id>/<iteration_id>", id)
	}
	for _, part := range parts {
		if !teamIterationUUIDPattern.MatchString(part) {
			return "", "", "", fmt.Errorf("invalid import id %q: %q is not a UUID, expected <project_id>/<team_id>/<iteration_id>", id, part)
		}
	}
	return parts[0], parts[1], parts[2], nil
}

// teamIterationParseUUID parses the iteration id of the configuration.
func teamIterationParseUUID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%q is not a valid UUID: %w", value, err)
	}
	return id, nil
}

// teamIterationFormatDate renders a date the service returned as an RFC 3339
// timestamp in UTC, the format betterado_iteration uses, or null when it is unset.
func teamIterationFormatDate(t *time.Time) types.String {
	if t == nil || t.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.UTC().Format(time.RFC3339))
}

// teamIterationFlatten builds the Terraform model from an iteration the service
// returned for the team. The ids come from the caller, who asked for them: the
// body's own id is only used to check it is the iteration that was asked for.
func teamIterationFlatten(projectID, teamID, iterationID string, got *adowork.TeamSettingsIteration) (teamIterationModel, error) {
	if got == nil {
		return teamIterationModel{}, fmt.Errorf("the service returned no iteration")
	}
	if got.Id != nil && !strings.EqualFold(got.Id.String(), iterationID) {
		return teamIterationModel{}, fmt.Errorf("the service returned iteration %s, want %s", got.Id.String(), iterationID)
	}
	model := teamIterationModel{
		ID:          types.StringValue(teamIterationResourceID(projectID, teamID, iterationID)),
		ProjectID:   types.StringValue(projectID),
		TeamID:      types.StringValue(teamID),
		IterationID: types.StringValue(iterationID),
		Name:        types.StringValue(teamIterationString(got.Name)),
		Path:        types.StringValue(teamIterationString(got.Path)),
		StartDate:   types.StringNull(),
		FinishDate:  types.StringNull(),
		TimeFrame:   types.StringNull(),
	}
	if attrs := got.Attributes; attrs != nil {
		if attrs.StartDate != nil {
			model.StartDate = teamIterationFormatDate(&attrs.StartDate.Time)
		}
		if attrs.FinishDate != nil {
			model.FinishDate = teamIterationFormatDate(&attrs.FinishDate.Time)
		}
		if attrs.TimeFrame != nil {
			model.TimeFrame = types.StringValue(string(*attrs.TimeFrame))
		}
	}
	return model, nil
}

func teamIterationString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
