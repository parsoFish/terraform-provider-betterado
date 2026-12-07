package build

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// buildRetentionLeaseModel is the state of one betterado_build_retention_lease.
type buildRetentionLeaseModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	RunID           types.Int64  `tfsdk:"run_id"`
	DefinitionID    types.Int64  `tfsdk:"definition_id"`
	OwnerID         types.String `tfsdk:"owner_id"`
	DaysValid       types.Int64  `tfsdk:"days_valid"`
	ProtectPipeline types.Bool   `tfsdk:"protect_pipeline"`
	CreatedOn       types.String `tfsdk:"created_on"`
	ValidUntil      types.String `tfsdk:"valid_until"`
}

// buildRetentionLeaseTime formats an API timestamp the way state keeps it.
func buildRetentionLeaseTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// buildRetentionLeaseDaysValid derives the number of days a lease is valid from its dates. The
// service reports the last valid day, not the number of days it was asked for.
func buildRetentionLeaseDaysValid(created, until time.Time) int64 {
	day := 24 * time.Hour
	return int64(until.UTC().Truncate(day).Sub(created.UTC().Truncate(day)) / day)
}

// buildRetentionLeaseFlatten sets the fields the API reports. days_valid is kept as it is in the
// model unless it is not known (an import), or the lease's end date moved since it was last read
// (a change made outside Terraform), in which case it is derived from the dates.
func buildRetentionLeaseFlatten(l *build.RetentionLease, project string, m *buildRetentionLeaseModel) {
	priorUntil := m.ValidUntil
	m.ProjectID = types.StringValue(project)
	if l.LeaseId != nil {
		m.ID = types.StringValue(strconv.Itoa(*l.LeaseId))
	}
	if l.RunId != nil {
		m.RunID = types.Int64Value(int64(*l.RunId))
	}
	if l.DefinitionId != nil {
		m.DefinitionID = types.Int64Value(int64(*l.DefinitionId))
	}
	m.OwnerID = types.StringPointerValue(l.OwnerId)
	m.ProtectPipeline = types.BoolValue(l.ProtectPipeline != nil && *l.ProtectPipeline)
	m.CreatedOn = buildRetentionLeaseTime(l.CreatedOn)
	m.ValidUntil = buildRetentionLeaseTime(l.ValidUntil)

	if l.CreatedOn != nil && l.ValidUntil != nil {
		moved := !priorUntil.IsNull() && !priorUntil.IsUnknown() && priorUntil.ValueString() != m.ValidUntil.ValueString()
		if m.DaysValid.IsNull() || m.DaysValid.IsUnknown() || moved {
			m.DaysValid = types.Int64Value(buildRetentionLeaseDaysValid(l.CreatedOn.Time, l.ValidUntil.Time))
		}
	}
}

// buildRetentionLeaseParseID splits "<project>/<lease id>".
func buildRetentionLeaseParseID(id string) (project string, leaseID int, err error) {
	cut := strings.LastIndex(id, "/")
	if cut <= 0 || cut == len(id)-1 {
		return "", 0, fmt.Errorf("expected <project ID or name>/<lease ID>, got %q", id)
	}
	n, convErr := strconv.Atoi(id[cut+1:])
	if convErr != nil || n <= 0 {
		return "", 0, fmt.Errorf("the lease ID %q is not a positive number", id[cut+1:])
	}
	return id[:cut], n, nil
}

// buildRetentionLeaseIDFromState reads the lease ID kept in the `id` attribute.
func buildRetentionLeaseIDFromState(id string) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("the lease ID %q in state is not a positive number", id)
	}
	return n, nil
}

// buildRetentionLeaseUUIDPattern matches a UUID in its canonical text form.
var buildRetentionLeaseUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// buildRetentionLeaseServiceMissing reports the answer the service gives for a lease it does not
// have: HTTP 500 with a NullReferenceException.
func buildRetentionLeaseServiceMissing(err error) bool {
	return utils.ResponseWasStatusCode(err, http.StatusInternalServerError) && utils.ResponseWasTypeKey(err, "NullReferenceException")
}
