package work

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
)

// iterationCapacitiesUUIDPattern matches the canonical form of a UUID.
var iterationCapacitiesUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// iterationCapacitiesTeamAttrTypes is the object type of one entry of the teams list.
var iterationCapacitiesTeamAttrTypes = map[string]attr.Type{
	"team_id":               types.StringType,
	"team_capacity_per_day": types.Float64Type,
	"team_total_days_off":   types.Int64Type,
}

// iterationCapacitiesModel is the Terraform model of the betterado_iteration_capacities
// data source.
type iterationCapacitiesModel struct {
	ID                           types.String  `tfsdk:"id"`
	ProjectID                    types.String  `tfsdk:"project_id"`
	IterationID                  types.String  `tfsdk:"iteration_id"`
	TotalIterationCapacityPerDay types.Float64 `tfsdk:"total_iteration_capacity_per_day"`
	TotalIterationDaysOff        types.Int64   `tfsdk:"total_iteration_days_off"`
	Teams                        types.List    `tfsdk:"teams"`
}

// iterationCapacitiesID is the id of the data source: "<project_id>/<iteration_id>".
func iterationCapacitiesID(projectID, iterationID string) string {
	return projectID + "/" + iterationID
}

// iterationCapacitiesParseUUID parses the iteration id of the configuration.
func iterationCapacitiesParseUUID(value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%q is not a valid UUID: %w", value, err)
	}
	return id, nil
}

// iterationCapacitiesFlatten builds the data source state from the capacity roll-up the
// service returned. A value the service omitted is null, never a made-up zero. The teams are
// sorted by id so the state does not depend on the order the service answers in.
func iterationCapacitiesFlatten(projectID, iterationID string, got *adowork.IterationCapacity) (iterationCapacitiesModel, error) {
	if got == nil {
		return iterationCapacitiesModel{}, fmt.Errorf("the service returned no capacity for iteration %s", iterationID)
	}
	model := iterationCapacitiesModel{
		ID:                           types.StringValue(iterationCapacitiesID(projectID, iterationID)),
		ProjectID:                    types.StringValue(projectID),
		IterationID:                  types.StringValue(iterationID),
		TotalIterationCapacityPerDay: types.Float64Null(),
		TotalIterationDaysOff:        types.Int64Null(),
	}
	if got.TotalIterationCapacityPerDay != nil {
		model.TotalIterationCapacityPerDay = types.Float64Value(*got.TotalIterationCapacityPerDay)
	}
	if got.TotalIterationDaysOff != nil {
		model.TotalIterationDaysOff = types.Int64Value(int64(*got.TotalIterationDaysOff))
	}

	teams := []adowork.TeamCapacityTotals{}
	if got.Teams != nil {
		teams = append(teams, *got.Teams...)
	}
	sort.SliceStable(teams, func(i, j int) bool {
		return iterationCapacitiesTeamKey(teams[i]) < iterationCapacitiesTeamKey(teams[j])
	})
	elements := make([]attr.Value, 0, len(teams))
	for _, team := range teams {
		teamID := types.StringNull()
		if team.TeamId != nil {
			teamID = types.StringValue(team.TeamId.String())
		}
		perDay := types.Float64Null()
		if team.TeamCapacityPerDay != nil {
			perDay = types.Float64Value(*team.TeamCapacityPerDay)
		}
		daysOff := types.Int64Null()
		if team.TeamTotalDaysOff != nil {
			daysOff = types.Int64Value(int64(*team.TeamTotalDaysOff))
		}
		obj, diags := types.ObjectValue(iterationCapacitiesTeamAttrTypes, map[string]attr.Value{
			"team_id":               teamID,
			"team_capacity_per_day": perDay,
			"team_total_days_off":   daysOff,
		})
		if diags.HasError() {
			return iterationCapacitiesModel{}, fmt.Errorf("building the team entry: %v", diags)
		}
		elements = append(elements, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: iterationCapacitiesTeamAttrTypes}, elements)
	if diags.HasError() {
		return iterationCapacitiesModel{}, fmt.Errorf("building the teams list: %v", diags)
	}
	model.Teams = list
	return model, nil
}

func iterationCapacitiesTeamKey(team adowork.TeamCapacityTotals) string {
	if team.TeamId == nil {
		return ""
	}
	return team.TeamId.String()
}
