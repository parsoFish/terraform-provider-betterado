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

// requiredTemplateIssueAttrTypes is the object type of the computed `issue` attribute.
var requiredTemplateIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

// requiredTemplateEnvelope carries the server-assigned fields of a check configuration that
// the required template resource and data source expose as computed attributes.
type requiredTemplateEnvelope struct {
	TargetResourceName types.String
	CheckTypeName      types.String
	CreatedBy          types.String
	CreatedOn          types.String
	ModifiedBy         types.String
	ModifiedOn         types.String
	Issue              types.Object
}

func requiredTemplateStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// requiredTemplateTimeOrNull renders a service timestamp as RFC 3339 in UTC, or null when absent.
func requiredTemplateTimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// requiredTemplateEnvelopeFromCheck reads the server-assigned fields out of a check configuration.
func requiredTemplateEnvelopeFromCheck(check *pipelineschecksextras.CheckConfiguration) requiredTemplateEnvelope {
	env := requiredTemplateEnvelope{
		TargetResourceName: types.StringNull(),
		CheckTypeName:      types.StringNull(),
		CreatedBy:          types.StringNull(),
		CreatedOn:          types.StringNull(),
		ModifiedBy:         types.StringNull(),
		ModifiedOn:         types.StringNull(),
		Issue:              types.ObjectNull(requiredTemplateIssueAttrTypes),
	}
	if check == nil {
		return env
	}
	if check.Resource != nil {
		env.TargetResourceName = requiredTemplateStringOrNull(check.Resource.Name)
	}
	if check.Type != nil {
		env.CheckTypeName = requiredTemplateStringOrNull(check.Type.Name)
	}
	if check.CreatedBy != nil {
		env.CreatedBy = requiredTemplateStringOrNull(check.CreatedBy.DisplayName)
	}
	env.CreatedOn = requiredTemplateTimeOrNull(check.CreatedOn)
	if check.ModifiedBy != nil {
		env.ModifiedBy = requiredTemplateStringOrNull(check.ModifiedBy.DisplayName)
	}
	env.ModifiedOn = requiredTemplateTimeOrNull(check.ModifiedOn)
	if check.Issue != nil {
		issueType := types.StringNull()
		if check.Issue.Type != nil {
			issueType = types.StringValue(string(*check.Issue.Type))
		}
		env.Issue = types.ObjectValueMust(requiredTemplateIssueAttrTypes, map[string]attr.Value{
			"type":             issueType,
			"message":          requiredTemplateStringOrNull(check.Issue.Message),
			"detailed_message": requiredTemplateStringOrNull(check.Issue.DetailedMessage),
		})
	}
	return env
}

func (m *requiredTemplateModel) applyEnvelope(env requiredTemplateEnvelope) {
	m.TargetResourceName = env.TargetResourceName
	m.CheckTypeName = env.CheckTypeName
	m.CreatedBy = env.CreatedBy
	m.CreatedOn = env.CreatedOn
	m.ModifiedBy = env.ModifiedBy
	m.ModifiedOn = env.ModifiedOn
	m.Issue = env.Issue
}

// requiredTemplateApplyWriteResponse completes a planned model from the response of a create or
// update call: the id, the version the service assigned, the timeout it stored and the
// server-assigned fields. The service can still serve the previous revision for a moment after
// a write, so the state is never built from a read issued straight after it. Every configurable
// attribute keeps its planned value.
func requiredTemplateApplyWriteResponse(model *requiredTemplateModel, written *pipelineschecksextras.CheckConfiguration) error {
	if written == nil || written.Id == nil {
		return fmt.Errorf("the service returned no check configuration id")
	}
	model.ID = types.StringValue(strconv.Itoa(*written.Id))
	model.Version = types.Int64Null()
	if written.Version != nil {
		model.Version = types.Int64Value(int64(*written.Version))
	}
	if written.Timeout != nil {
		model.Timeout = types.Int64Value(int64(*written.Timeout))
	} else if model.Timeout.IsUnknown() {
		model.Timeout = types.Int64Null()
	}
	model.applyEnvelope(requiredTemplateEnvelopeFromCheck(written))
	return nil
}
