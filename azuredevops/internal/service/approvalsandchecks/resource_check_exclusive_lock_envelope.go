package approvalsandchecks

import (
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// exclusiveLockSettingLockBehavior is the key of the lock behaviour in the check settings.
const exclusiveLockSettingLockBehavior = "lockBehavior"

// exclusiveLockIssueAttrTypes is the object type of the computed `issue` attribute.
var exclusiveLockIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

// exclusiveLockEnvelope carries the server-assigned fields of a check configuration that
// the exclusive lock resource and data source expose as computed attributes.
type exclusiveLockEnvelope struct {
	TargetResourceName types.String
	CheckTypeName      types.String
	CreatedBy          types.String
	CreatedOn          types.String
	ModifiedBy         types.String
	ModifiedOn         types.String
	Issue              types.Object
}

func exclusiveLockStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// exclusiveLockTimeOrNull renders a service timestamp as RFC 3339 in UTC, or null when absent.
func exclusiveLockTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// exclusiveLockEnvelopeFromCheck reads the server-assigned fields out of a check configuration.
func exclusiveLockEnvelopeFromCheck(check *pipelineschecksextras.CheckConfiguration) exclusiveLockEnvelope {
	env := exclusiveLockEnvelope{
		TargetResourceName: types.StringNull(),
		CheckTypeName:      types.StringNull(),
		CreatedBy:          types.StringNull(),
		CreatedOn:          types.StringNull(),
		ModifiedBy:         types.StringNull(),
		ModifiedOn:         types.StringNull(),
		Issue:              types.ObjectNull(exclusiveLockIssueAttrTypes),
	}
	if check == nil {
		return env
	}
	if check.Resource != nil {
		env.TargetResourceName = exclusiveLockStringOrNull(check.Resource.Name)
	}
	if check.Type != nil {
		env.CheckTypeName = exclusiveLockStringOrNull(check.Type.Name)
	}
	if check.CreatedBy != nil {
		env.CreatedBy = exclusiveLockStringOrNull(check.CreatedBy.DisplayName)
	}
	env.CreatedOn = exclusiveLockTimeOrNull(check.CreatedOn)
	if check.ModifiedBy != nil {
		env.ModifiedBy = exclusiveLockStringOrNull(check.ModifiedBy.DisplayName)
	}
	env.ModifiedOn = exclusiveLockTimeOrNull(check.ModifiedOn)
	if check.Issue != nil {
		issueType := types.StringNull()
		if check.Issue.Type != nil {
			issueType = types.StringValue(string(*check.Issue.Type))
		}
		env.Issue = types.ObjectValueMust(exclusiveLockIssueAttrTypes, map[string]attr.Value{
			"type":             issueType,
			"message":          exclusiveLockStringOrNull(check.Issue.Message),
			"detailed_message": exclusiveLockStringOrNull(check.Issue.DetailedMessage),
		})
	}
	return env
}

// exclusiveLockApplyEnvelope copies the server-assigned fields into the model.
func exclusiveLockApplyEnvelope(model *exclusiveLockModel, env exclusiveLockEnvelope) {
	model.TargetResourceName = env.TargetResourceName
	model.CheckTypeName = env.CheckTypeName
	model.CreatedBy = env.CreatedBy
	model.CreatedOn = env.CreatedOn
	model.ModifiedBy = env.ModifiedBy
	model.ModifiedOn = env.ModifiedOn
	model.Issue = env.Issue
}

// exclusiveLockBehaviorOf returns the lock behaviour in the settings of a check, or "" when
// the service did not report one.
func exclusiveLockBehaviorOf(check *pipelineschecksextras.CheckConfiguration) string {
	if check == nil || check.Settings == nil {
		return ""
	}
	settings, err := settingsAsMap(check.Settings)
	if err != nil {
		return ""
	}
	behavior, _ := settings[exclusiveLockSettingLockBehavior].(string) //nolint:errcheck // an absent or non-string setting reads as unreported
	return behavior
}

// exclusiveLockBehaviorOrDefault returns the lock behaviour of a check. The service stores
// none for a check written without one and applies sequential locking to it.
func exclusiveLockBehaviorOrDefault(check *pipelineschecksextras.CheckConfiguration) string {
	if behavior := exclusiveLockBehaviorOf(check); behavior != "" {
		return behavior
	}
	return exclusiveLockBehaviorSequential
}

// exclusiveLockApplyWriteResponse completes a planned model from the response of a create or
// update call: the id, the version the service assigned, and the server-assigned fields.
// Every configurable attribute keeps its planned value.
func exclusiveLockApplyWriteResponse(model *exclusiveLockModel, written *pipelineschecksextras.CheckConfiguration) error {
	if written == nil || written.Id == nil {
		return fmt.Errorf("the service returned no check configuration id")
	}
	model.ID = types.StringValue(strconv.Itoa(*written.Id))
	model.Version = types.Int64Null()
	if written.Version != nil {
		model.Version = types.Int64Value(int64(*written.Version))
	}
	if model.Timeout.IsUnknown() || model.Timeout.IsNull() {
		model.Timeout = types.Int64Value(exclusiveLockDefaultTimeoutMinutes)
		if written.Timeout != nil {
			model.Timeout = types.Int64Value(int64(*written.Timeout))
		}
	}
	exclusiveLockApplyEnvelope(model, exclusiveLockEnvelopeFromCheck(written))
	if model.LockBehavior.IsUnknown() || model.LockBehavior.IsNull() {
		model.LockBehavior = types.StringValue(exclusiveLockBehaviorOrDefault(written))
	}
	return nil
}
