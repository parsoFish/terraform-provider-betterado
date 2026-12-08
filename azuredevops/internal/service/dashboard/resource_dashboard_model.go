package dashboard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azdodashboard "github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// dashboardIDPattern matches the canonical 8-4-4-4-12 form of a UUID. The
// provider stores project, team and dashboard ids in this form only.
var dashboardIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var dashboardTeamIDPattern = regexp.MustCompile(`^$|` + dashboardIDPattern.String()[1:])

// dashboardIDValidators rejects anything but a UUID, which is what Read and
// ImportState parse the attribute as.
func dashboardIDValidators() []validator.String {
	return []validator.String{
		validate.UUIDStringCanonical(),
	}
}

// dashboardTeamIDValidators is dashboardIDValidators, and also takes an empty
// string, which the resource has always read as "no team" (a variable that
// defaults to "" is a common way to switch the team off).
func dashboardTeamIDValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(dashboardTeamIDPattern, "must be a UUID (for example ce2a6dc5-7ad5-4348-a5c5-0b00956ac789) or empty"),
	}
}

// dashboardNameMaxLength is the longest name the service accepts (VS402422).
const dashboardNameMaxLength = 32

// dashboardNameLengthPattern counts characters (runes), as the service does;
// stringvalidator.LengthBetween counts bytes.
var dashboardNameLengthPattern = regexp.MustCompile(fmt.Sprintf(`(?s)^.{1,%d}$`, dashboardNameMaxLength))

// dashboardNameValidators rejects what the service refuses at apply time: an
// empty or blank name (VS402419) and one over 32 characters (VS402422).
func dashboardNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(dashboardNameLengthPattern, fmt.Sprintf("must be 1 to %d characters", dashboardNameMaxLength)),
		stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not consist of white space only"),
	}
}

// dashboardModel is the Terraform state model for betterado_dashboard.
type dashboardModel struct {
	ID                     types.String `tfsdk:"id"`
	Name                   types.String `tfsdk:"name"`
	ProjectID              types.String `tfsdk:"project_id"`
	TeamID                 types.String `tfsdk:"team_id"`
	Description            types.String `tfsdk:"description"`
	RefreshInterval        types.Int64  `tfsdk:"refresh_interval"`
	Position               types.Int64  `tfsdk:"position"`
	OwnerID                types.String `tfsdk:"owner_id"`
	DashboardScope         types.String `tfsdk:"dashboard_scope"`
	ETag                   types.String `tfsdk:"etag"`
	ModifiedBy             types.String `tfsdk:"modified_by"`
	ModifiedDate           types.String `tfsdk:"modified_date"`
	WidgetIDs              types.List   `tfsdk:"widget_ids"`
	GlobalParametersConfig types.String `tfsdk:"global_parameters_config"`
}

// dashboardPlannedDescription is the description a create writes: an unset
// (unknown) one is written as empty.
func dashboardPlannedDescription(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// dashboardStringOrNull is the value of an optional API string as a computed
// attribute: a known value, or a known null.
func dashboardStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// dashboardUUIDOrNull is dashboardStringOrNull for an optional UUID.
func dashboardUUIDOrNull(v *uuid.UUID) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.String())
}

// dashboardWidgetIDs lists the ids of the widgets the API returned, in the
// order the service reports them. A dashboard without widgets is an empty list.
func dashboardWidgetIDs(widgets *[]azdodashboard.Widget) (types.List, error) {
	elems := []attr.Value{}
	if widgets != nil {
		for _, w := range *widgets {
			if w.Id == nil {
				return types.ListNull(types.StringType), fmt.Errorf("the service returned a widget without an id")
			}
			elems = append(elems, types.StringValue(w.Id.String()))
		}
	}
	list, diags := types.ListValue(types.StringType, elems)
	if diags.HasError() {
		return types.ListNull(types.StringType), fmt.Errorf("building widget_ids: %v", diags)
	}
	return list, nil
}

// dashboardGlobalParameters renders the service's globalParametersConfig as
// JSON text; null when the service returns none.
func dashboardGlobalParameters(v interface{}) (types.String, error) {
	if v == nil {
		return types.StringNull(), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return types.StringNull(), fmt.Errorf("encoding globalParametersConfig: %w", err)
	}
	return types.StringValue(string(b)), nil
}

// dashboardApplyResponse copies what the service returned for a dashboard into
// the model. It is used on the response of a write as well as on a read, so a
// value the response omits means "unset", not "keep what was planned".
func dashboardApplyResponse(model *dashboardModel, d *azdodashboard.Dashboard) error {
	if d == nil {
		return fmt.Errorf("the service returned no dashboard")
	}
	if d.Id != nil {
		model.ID = types.StringValue(d.Id.String())
	}
	if d.Name != nil {
		model.Name = types.StringValue(*d.Name)
	}
	if d.Description != nil {
		model.Description = types.StringValue(*d.Description)
	} else {
		model.Description = types.StringValue("")
	}
	if d.RefreshInterval != nil {
		model.RefreshInterval = types.Int64Value(int64(*d.RefreshInterval))
	} else {
		model.RefreshInterval = types.Int64Value(0)
	}
	if d.Position != nil {
		model.Position = types.Int64Value(int64(*d.Position))
	} else if model.Position.IsUnknown() {
		model.Position = types.Int64Null()
	}
	model.OwnerID = dashboardUUIDOrNull(d.OwnerId)
	model.ModifiedBy = dashboardUUIDOrNull(d.ModifiedBy)
	model.ETag = dashboardStringOrNull(d.ETag)

	model.DashboardScope = types.StringNull()
	if d.DashboardScope != nil {
		model.DashboardScope = types.StringValue(string(*d.DashboardScope))
	}
	model.ModifiedDate = types.StringNull()
	// A group write (a position change) leaves the service reporting the zero
	// time for every dashboard of the group: that is "unknown", not a date.
	if d.ModifiedDate != nil && !d.ModifiedDate.Time.IsZero() {
		model.ModifiedDate = types.StringValue(d.ModifiedDate.Time.UTC().Format(time.RFC3339Nano))
	}

	widgetIDs, err := dashboardWidgetIDs(d.Widgets)
	if err != nil {
		return err
	}
	model.WidgetIDs = widgetIDs

	gpc, err := dashboardGlobalParameters(d.GlobalParametersConfig)
	if err != nil {
		return err
	}
	model.GlobalParametersConfig = gpc

	// team_id: take the group id from the response when the configuration did
	// not name a team (project-scoped dashboards have no group id).
	if (model.TeamID.IsNull() || model.TeamID.IsUnknown() || model.TeamID.ValueString() == "") && d.GroupId != nil {
		model.TeamID = types.StringValue(d.GroupId.String())
	}
	return nil
}
