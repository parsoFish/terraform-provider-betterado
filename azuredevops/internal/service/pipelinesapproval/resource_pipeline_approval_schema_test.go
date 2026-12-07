//go:build all || pipelinesapproval

package pipelinesapproval

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adoApproval "github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinesapproval"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pipelineApprovalValidateString(v validator.String, value types.String) bool {
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: value}, resp)
	return resp.Diagnostics.HasError()
}

// pipelineApprovalRejects runs the validators an attribute carries on one value.
func pipelineApprovalRejects(t *testing.T, name, value string) bool {
	t.Helper()
	var resp resource.SchemaResponse
	NewPipelineApprovalResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes[name].(schema.StringAttribute)
	require.True(t, ok, name)
	require.NotEmpty(t, attr.Validators, "%s carries a plan-time validator", name)
	for _, v := range attr.Validators {
		if pipelineApprovalValidateString(v, types.StringValue(value)) {
			return true
		}
	}
	return false
}

// pipelinesapproval-005: approval_id is checked at plan time, as are the other identifiers.
func TestPipelineApprovalResource_Validators(t *testing.T) {
	for _, name := range []string{"approval_id", "reassign_to", "assigned_approver"} {
		for _, ok := range []string{"22222222-2222-2222-2222-222222222222", "AAAAAAAA-bbbb-4ccc-8ddd-eeeeeeeeeeee"} {
			assert.False(t, pipelineApprovalRejects(t, name, ok), "%s %s", name, ok)
		}
		for _, bad := range []string{"", "not-a-uuid", "22222222222222222222222222222222", "{22222222-2222-2222-2222-222222222222}", "22222222-2222-2222-2222-22222222222g", " 22222222-2222-2222-2222-222222222222"} {
			assert.True(t, pipelineApprovalRejects(t, name, bad), "%s %q", name, bad)
		}
	}
	uuidCheck := pipelineApprovalUUIDValidator("approval_id")
	assert.False(t, pipelineApprovalValidateString(uuidCheck, types.StringUnknown()), "unknown values are not validated")
	assert.False(t, pipelineApprovalValidateString(uuidCheck, types.StringNull()), "null values are not validated")

	for _, ok := range []string{"2030-01-02T03:04:05Z", "2030-01-02T03:04:05.678+01:00"} {
		assert.False(t, pipelineApprovalRejects(t, "deferred_to", ok), ok)
	}
	for _, bad := range []string{"", "2030-01-02", "tomorrow", "2030-01-02 03:04:05"} {
		assert.True(t, pipelineApprovalRejects(t, "deferred_to", bad), bad)
	}

	// pipelinesapproval-008: deferred joins approved and rejected; anything else is refused.
	for _, ok := range []string{"approved", "rejected", "deferred", "pending"} {
		assert.False(t, pipelineApprovalRejects(t, "status", ok), ok)
	}
	for _, bad := range []string{"", "completed", "canceled", "Approved", "skipped"} {
		assert.True(t, pipelineApprovalRejects(t, "status", bad), bad)
	}
}

// The attributes that carry configuration or server state, and how each may be set.
func TestPipelineApprovalResource_SchemaShape(t *testing.T) {
	var resp resource.SchemaResponse
	NewPipelineApprovalResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	attrs := resp.Schema.Attributes

	for _, name := range []string{"project_id", "approval_id", "status"} {
		assert.True(t, attrs[name].IsRequired(), name)
	}
	for _, name := range []string{"deferred_to", "reassign_to", "assigned_approver"} {
		assert.True(t, attrs[name].IsOptional() && !attrs[name].IsComputed(), name)
	}
	assert.True(t, attrs["comment"].IsOptional() && attrs["comment"].IsComputed(), "comment is Optional+Computed: the service holds a value when it is unset")
	for _, name := range []string{
		"id", "created_on", "last_modified_on", "execution_order", "min_required_approvers", "instructions",
		"permissions", "blocked_approvers", "pipeline", "steps",
	} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), name)
	}
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
}

// pipelinesapproval-008: deferred is a status the resource accepts, with its date.
func TestPipelineApprovalValidateCombination(t *testing.T) {
	null, s := types.StringNull(), types.StringValue
	cases := []struct {
		name                     string
		status, reassign, defers types.String
		errorOn                  string // "" = valid
	}{
		{"approve", s("approved"), null, null, ""},
		{"reject", s("rejected"), null, null, ""},
		{"defer with a date", s("deferred"), null, s("2030-01-02T03:04:05Z"), ""},
		{"defer without a date", s("deferred"), null, null, "deferred_to"},
		{"a date without a deferral", s("approved"), null, s("2030-01-02T03:04:05Z"), "deferred_to"},
		{"reassign", s("pending"), s("33333333-3333-3333-3333-333333333333"), null, ""},
		{"pending without a new approver", s("pending"), null, null, "reassign_to"},
		{"reassign alongside a decision", s("approved"), s("33333333-3333-3333-3333-333333333333"), null, "reassign_to"},
		{"unknown values are not judged", types.StringUnknown(), s("33333333-3333-3333-3333-333333333333"), null, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := pipelineApprovalValidateCombination(tc.status, tc.reassign, tc.defers)
			if tc.errorOn == "" {
				assert.False(t, diags.HasError(), "%v", diags)
				return
			}
			require.True(t, diags.HasError())
			assert.Equal(t, path.Root(tc.errorOn), diags.Errors()[0].(interface{ Path() path.Path }).Path())
		})
	}
}

// pipelinesapproval-010..-031: every server-reported field reaches the state.
func TestPipelineApprovalFlatten(t *testing.T) {
	approved := adoApproval.ApprovalStatusValues.Approved
	update := adoApproval.ApprovalPermissionsValues.Update
	order, runID := 2, 9
	when := azuredevops.Time{Time: time.Date(2030, 1, 2, 3, 4, 5, 600000000, time.FixedZone("x", 3600))}
	identity := func(id string) *webapi.IdentityRef {
		return &webapi.IdentityRef{Id: &id, DisplayName: pipelineApprovalStr("Fabrikam " + id), UniqueName: pipelineApprovalStr(id + "@fabrikam.example")}
	}
	a := &adoApproval.Approval{
		Status:   &approved,
		Pipeline: &adoApproval.PipelineReference{Id: pipelineApprovalStr("7"), Name: pipelineApprovalStr("Contoso Web"), Owner: &adoApproval.PipelineOwnerReference{Id: &runID, Name: pipelineApprovalStr("run 9")}},
		Steps: &[]adoApproval.ApprovalStep{{
			Order: &order, Status: &approved, Comment: pipelineApprovalStr("fine"), Permissions: &update,
			InitiatedOn: &when, LastModifiedOn: &when, DeferredTo: &when,
			ActualApprover: identity("a"), AssignedApprover: identity("b"), LastModifiedBy: identity("c"),
			History: &[]adoApproval.ApprovalStepHistory{{AssignedTo: identity("d"), Comment: pipelineApprovalStr("handover"), CreatedBy: identity("e"), CreatedOn: &when}},
		}},
	}
	got, diags := pipelineApprovalFlatten(a)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "approved", got.OverallStatus.ValueString())
	assert.True(t, got.CreatedOn.IsNull() && got.ExecutionOrder.IsNull() && got.Permissions.IsNull() && got.MinRequiredApprovers.IsNull() && got.Instructions.IsNull(),
		"fields the service omitted are null, never unknown")
	assert.False(t, got.BlockedApprovers.IsNull(), "no blocked approvers is an empty list")
	assert.Empty(t, got.BlockedApprovers.Elements())

	pipeline := got.Pipeline.Attributes()
	assert.Equal(t, types.StringValue("7"), pipeline["id"])
	assert.Equal(t, types.StringValue("Contoso Web"), pipeline["name"])
	assert.Equal(t, types.Int64Value(9), pipeline["run_id"])
	assert.Equal(t, types.StringValue("run 9"), pipeline["run_name"])

	require.Len(t, got.Steps.Elements(), 1)
	step := got.Steps.Elements()[0].(types.Object).Attributes()
	assert.Equal(t, types.Int64Value(2), step["order"])
	assert.Equal(t, types.StringValue("approved"), step["status"])
	assert.Equal(t, types.StringValue("fine"), step["comment"])
	assert.Equal(t, types.StringValue("update"), step["permissions"])
	for _, f := range []string{"initiated_on", "last_modified_on", "deferred_to"} {
		assert.Equal(t, types.StringValue("2030-01-02T02:04:05.6Z"), step[f], f)
	}
	assert.Equal(t, types.StringValue("a"), step["actual_approver"].(types.Object).Attributes()["id"])
	assert.Equal(t, types.StringValue("b"), step["assigned_approver"].(types.Object).Attributes()["id"])
	assert.Equal(t, types.StringValue("c"), step["last_modified_by"].(types.Object).Attributes()["id"])
	assert.Equal(t, types.StringValue("Fabrikam a"), step["actual_approver"].(types.Object).Attributes()["display_name"])
	assert.Equal(t, types.StringValue("a@fabrikam.example"), step["actual_approver"].(types.Object).Attributes()["unique_name"])

	history := step["history"].(types.List).Elements()
	require.Len(t, history, 1)
	h := history[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("handover"), h["comment"])
	assert.Equal(t, types.StringValue("d"), h["assigned_to"].(types.Object).Attributes()["id"])
	assert.Equal(t, types.StringValue("e"), h["created_by"].(types.Object).Attributes()["id"])
	assert.Equal(t, types.StringValue("2030-01-02T02:04:05.6Z"), h["created_on"])

	// An approval with nothing but a status still flattens to a fully known state.
	bare, diags := pipelineApprovalFlatten(&adoApproval.Approval{})
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, bare.OverallStatus.IsNull() && bare.Pipeline.IsNull())
	assert.False(t, bare.Steps.IsNull() || bare.Steps.IsUnknown())
}

// pipelinesapproval-003/-071: which status and which comment the state shows.
func TestPipelineApprovalResolveStatusAndComment(t *testing.T) {
	mk := func(overall adoApproval.ApprovalStatus, steps ...adoApproval.ApprovalStep) *adoApproval.Approval {
		return &adoApproval.Approval{Status: &overall, Steps: &steps}
	}
	step := func(status adoApproval.ApprovalStatus, comment string, at int) adoApproval.ApprovalStep {
		when := azuredevops.Time{Time: time.Date(2030, 1, 1, 0, 0, at, 0, time.UTC)}
		s := adoApproval.ApprovalStep{Status: &status, LastModifiedOn: &when}
		if comment != "" {
			s.Comment = &comment
		}
		return s
	}
	v := adoApproval.ApprovalStatusValues

	assert.Equal(t, "approved", pipelineApprovalResolveStatus(types.StringNull(), mk(v.Approved)).ValueString(), "import: the overall status")
	assert.Equal(t, "rejected", pipelineApprovalResolveStatus(types.StringValue("approved"), mk(v.Rejected)).ValueString(), "drift is shown")
	assert.Equal(t, "approved", pipelineApprovalResolveStatus(types.StringValue("approved"), mk(v.Pending, step(v.Approved, "", 1), step(v.Pending, "", 2))).ValueString(),
		"another approver is still to act: the recorded decision stays")
	assert.Equal(t, "pending", pipelineApprovalResolveStatus(types.StringValue("approved"), mk(v.Pending, step(v.Pending, "", 1))).ValueString(),
		"no step shows the decision: the overall status is shown")
	assert.Equal(t, "canceled", pipelineApprovalResolveStatus(types.StringValue("approved"), mk(v.Canceled, step(v.Approved, "", 1))).ValueString(),
		"a run that moved on is shown as it is")
	assert.Equal(t, "pending", pipelineApprovalResolveStatus(types.StringValue("pending"), mk(v.Pending)).ValueString())

	approved := types.StringValue("approved")
	two := mk(v.Approved, step(v.Approved, "old", 1), step(v.Approved, "newest", 3), step(v.Approved, "middle", 2))
	assert.Equal(t, "newest", pipelineApprovalResolveComment(types.StringValue("configured"), approved, two).ValueString(),
		"the most recently modified decision step wins")
	other := mk(v.Pending, step(v.Pending, "from a pending step", 1))
	assert.Equal(t, "configured", pipelineApprovalResolveComment(types.StringValue("configured"), approved, other).ValueString(),
		"no step carries the decision: the prior comment stays")
	assert.True(t, pipelineApprovalResolveComment(types.StringUnknown(), approved, other).IsNull(), "an unknown prior comment resolves to null")
	assert.True(t, pipelineApprovalResolveComment(types.StringNull(), approved, mk(v.Approved, step(v.Approved, "", 1))).IsNull())
}
