//go:build all || workitemtracking

package workitemtracking

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workItemOpSummary renders operations as "op path=value" for readable assertions.
func workItemOpSummary(ops []webapi.JsonPatchOperation) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		s := string(*op.Op) + " " + *op.Path
		if op.Value != nil {
			s += "="
			switch v := op.Value.(type) {
			case string:
				s += v
			case bool:
				s += map[bool]string{true: "true", false: "false"}[v]
			default:
				s += "<obj>"
			}
		}
		out = append(out, s)
	}
	return out
}

// workItemUnknownPlan is a plan whose Optional+Computed attributes are still unknown.
func workItemUnknownPlan() workItemModel {
	m := workItemNullModel()
	m.Title = types.StringValue("t")
	m.Type = types.StringValue("Issue")
	m.ProjectID = types.StringValue("00000000-0000-0000-0000-000000000001")
	m.State = types.StringUnknown()
	m.AreaPath = types.StringUnknown()
	m.IterationPath = types.StringUnknown()
	m.Description = types.StringUnknown()
	m.AssignedTo = types.StringUnknown()
	m.BoardColumn = types.StringUnknown()
	m.BoardLane = types.StringUnknown()
	m.BoardColumnDone = types.BoolUnknown()
	return m
}

// wit-023
func TestWorkItemOrgURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://dev.azure.com/acme", "https://dev.azure.com/acme"},
		{"https://dev.azure.com/acme/", "https://dev.azure.com/acme"},
		{"https://acme.visualstudio.com", "https://acme.visualstudio.com"},
		{" https://acme.visualstudio.com/ ", "https://acme.visualstudio.com"},
		{"https://tfs.example.com/tfs/DefaultCollection", "https://tfs.example.com/tfs/DefaultCollection"},
	} {
		got, err := workItemOrgURL(tc.in)
		require.NoError(t, err, tc.in)
		assert.Equal(t, tc.want, got)
	}
	for _, bad := range []string{"", "acme", "dev.azure.com/acme", "https://"} {
		_, err := workItemOrgURL(bad)
		assert.Error(t, err, "rejects %q instead of panicking", bad)
	}
	assert.Equal(t, "https://acme.visualstudio.com/_apis/wit/workItems/7", workItemAPIURL("https://acme.visualstudio.com/", "7"))
}

func TestWorkItemExpandSystemFields_createWritesConfiguredOptionalFields(t *testing.T) {
	plan := workItemUnknownPlan()
	plan.AssignedTo = types.StringValue("someone@example.com")
	plan.BoardColumn = types.StringValue("Active")
	plan.BoardLane = types.StringValue("Expedite")
	plan.BoardColumnDone = types.BoolValue(true)

	got := workItemOpSummary(fwExpandSystemFields(plan, nil, nil))
	assert.Equal(t, []string{
		"add /fields/System.WorkItemType=Issue",
		"add /fields/System.Title=t",
		"add /fields/System.Description=",
		"add /fields/System.AssignedTo=someone@example.com",
		"add /fields/System.BoardColumn=Active",
		"add /fields/System.BoardLane=Expedite",
		"add /fields/System.BoardColumnDone=true",
	}, got)
}

func TestWorkItemExpandSystemFields_unknownOptionalFieldsAreNotWritten(t *testing.T) {
	got := workItemOpSummary(fwExpandSystemFields(workItemUnknownPlan(), nil, nil))
	for _, op := range got {
		assert.NotContains(t, op, "AssignedTo")
		assert.NotContains(t, op, "Board")
	}
}

// wit-020: the type is sent only when it changed, ahead of the state.
func TestWorkItemExpandSystemFields_typeChangeGoesFirst(t *testing.T) {
	prior := workItemUnknownPlan()
	prior.Description = types.StringValue("")
	plan := prior
	plan.Type = types.StringValue("Bug")
	plan.State = types.StringValue("Active")

	got := workItemOpSummary(fwExpandSystemFields(plan, nil, &prior))
	require.NotEmpty(t, got)
	assert.Equal(t, "add /fields/System.WorkItemType=Bug", got[0])

	unchanged := workItemOpSummary(fwExpandSystemFields(prior, nil, &prior))
	for _, op := range unchanged {
		assert.NotContains(t, op, "WorkItemType")
	}
}

func TestWorkItemExpandSystemFields_updateSkipsUnchangedOptionalFields(t *testing.T) {
	prior := workItemUnknownPlan()
	prior.Description = types.StringValue("d")
	prior.AssignedTo = types.StringValue("a@example.com")
	plan := prior
	assert.NotContains(t, strings.Join(workItemOpSummary(fwExpandSystemFields(plan, nil, &prior)), "\n"), "AssignedTo")
	plan.AssignedTo = types.StringValue("")
	assert.Contains(t, workItemOpSummary(fwExpandSystemFields(plan, nil, &prior)), "add /fields/System.AssignedTo=")
}

// wit-021
func TestWorkItemExpandAdditionalFieldsCreate_invalidJSONIsAnError(t *testing.T) {
	plan := workItemUnknownPlan()
	plan.AdditionalFieldsJSON = types.StringValue(`{"a": `)
	_, err := fwExpandAdditionalFieldsCreate(plan, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "additional_fields_json")

	plan.AdditionalFieldsJSON = types.StringValue(`{"Custom.A": "x"}`)
	ops, err := fwExpandAdditionalFieldsCreate(plan, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"add /fields/Custom.A=x"}, workItemOpSummary(ops))

	plan.AdditionalFieldsJSON = types.StringNull()
	ops, err = fwExpandAdditionalFieldsCreate(plan, nil)
	require.NoError(t, err)
	assert.Empty(t, ops)
}

func TestWorkItemExpandAdditionalFieldsUpdate_removeReplaceAdd(t *testing.T) {
	prior := workItemUnknownPlan()
	prior.AdditionalFieldsJSON = types.StringValue(`{"Custom.Gone":"1","Custom.Keep":"1"}`)
	plan := prior
	plan.AdditionalFieldsJSON = types.StringValue(`{"Custom.Keep":"2","Custom.New":"3"}`)
	server := map[string]interface{}{"Custom.Gone": "1", "Custom.Keep": "1"}

	ops, err := fwExpandAdditionalFieldsUpdate(plan, prior, server, nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"remove /fields/Custom.Gone",
		"replace /fields/Custom.Keep=2",
		"add /fields/Custom.New=3",
	}, workItemOpSummary(ops))

	_, err = fwExpandAdditionalFieldsUpdate(func() workItemModel { p := plan; p.AdditionalFieldsJSON = types.StringValue("{"); return p }(), prior, server, nil)
	require.Error(t, err)
}

func TestWorkItemExpandTags(t *testing.T) {
	plan := workItemUnknownPlan()
	assert.Equal(t, []string{"add /fields/System.Tags="}, workItemOpSummary(fwExpandTags(plan, nil, webapi.OperationValues.Add)))
	plan.Tags = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("only")})
	assert.Equal(t, []string{"replace /fields/System.Tags=only"}, workItemOpSummary(fwExpandTags(plan, nil, webapi.OperationValues.Replace)))
}
