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

// restAPICheckIssueAttrTypes is the object type of the computed `issue` attribute.
var restAPICheckIssueAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"message":          types.StringType,
	"detailed_message": types.StringType,
}

// restAPICheckEnvelope carries the server-assigned fields of a check configuration that
// the check_rest_api resource and data source expose as computed attributes.
type restAPICheckEnvelope struct {
	TargetResourceName types.String
	CheckTypeName      types.String
	CreatedBy          types.String
	CreatedOn          types.String
	ModifiedBy         types.String
	ModifiedOn         types.String
	Issue              types.Object
}

// restAPIStringOrNull returns a null string for a nil pointer.
func restAPIStringOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// restAPITimeOrNull renders a service timestamp as RFC 3339 in UTC, or null when absent.
func restAPITimeOrNull(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// restAPIEnvelopeFromCheck reads the server-assigned fields out of a check configuration.
func restAPIEnvelopeFromCheck(check *pipelineschecksextras.CheckConfiguration) restAPICheckEnvelope {
	env := restAPICheckEnvelope{
		TargetResourceName: types.StringNull(),
		CheckTypeName:      types.StringNull(),
		CreatedBy:          types.StringNull(),
		CreatedOn:          types.StringNull(),
		ModifiedBy:         types.StringNull(),
		ModifiedOn:         types.StringNull(),
		Issue:              types.ObjectNull(restAPICheckIssueAttrTypes),
	}
	if check == nil {
		return env
	}
	if check.Resource != nil {
		env.TargetResourceName = restAPIStringOrNull(check.Resource.Name)
	}
	if check.Type != nil {
		env.CheckTypeName = restAPIStringOrNull(check.Type.Name)
	}
	if check.CreatedBy != nil {
		env.CreatedBy = restAPIStringOrNull(check.CreatedBy.DisplayName)
	}
	env.CreatedOn = restAPITimeOrNull(check.CreatedOn)
	if check.ModifiedBy != nil {
		env.ModifiedBy = restAPIStringOrNull(check.ModifiedBy.DisplayName)
	}
	env.ModifiedOn = restAPITimeOrNull(check.ModifiedOn)
	if check.Issue != nil {
		issueType := types.StringNull()
		if check.Issue.Type != nil {
			issueType = types.StringValue(string(*check.Issue.Type))
		}
		env.Issue = types.ObjectValueMust(restAPICheckIssueAttrTypes, map[string]attr.Value{
			"type":             issueType,
			"message":          restAPIStringOrNull(check.Issue.Message),
			"detailed_message": restAPIStringOrNull(check.Issue.DetailedMessage),
		})
	}
	return env
}

// restAPIApplyEnvelope copies the server-assigned fields into the model.
func restAPIApplyEnvelope(model *restAPIModel, env restAPICheckEnvelope) {
	model.TargetResourceName = env.TargetResourceName
	model.CheckTypeName = env.CheckTypeName
	model.CreatedBy = env.CreatedBy
	model.CreatedOn = env.CreatedOn
	model.ModifiedBy = env.ModifiedBy
	model.ModifiedOn = env.ModifiedOn
	model.Issue = env.Issue
}

// restAPIApplyWriteResponse completes a planned model from the response of a create or
// update call: the id, the version the service assigned, and the server-assigned fields.
// Every configurable attribute keeps its planned value.
func restAPIApplyWriteResponse(model *restAPIModel, written *pipelineschecksextras.CheckConfiguration) error {
	if written == nil || written.Id == nil {
		return fmt.Errorf("the service returned no check configuration id")
	}
	model.ID = types.StringValue(strconv.Itoa(*written.Id))
	model.Version = types.Int64Null()
	if written.Version != nil {
		model.Version = types.Int64Value(int64(*written.Version))
	}
	restAPIApplyEnvelope(model, restAPIEnvelopeFromCheck(written))
	return nil
}
