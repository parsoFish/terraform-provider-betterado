package workitemtracking

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// workItemOrgURL validates the organization URL the client was configured with and
// returns it without a trailing slash. Any host form is accepted
// (dev.azure.com/<org>, <org>.visualstudio.com, an on-premises collection).
func workItemOrgURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("the configured organization URL %q is not an absolute URL", raw)
	}
	return trimmed, nil
}

// workItemAPIURL is the URL a link to work item id is written with.
func workItemAPIURL(orgURL, id string) string {
	return fmt.Sprintf("%s/_apis/wit/workItems/%s", strings.TrimRight(orgURL, "/"), id)
}

func workItemAddField(ops []webapi.JsonPatchOperation, field string, value interface{}) []webapi.JsonPatchOperation {
	return append(ops, webapi.JsonPatchOperation{
		Op:    &webapi.OperationValues.Add,
		Path:  converter.String("/fields/" + field),
		Value: value,
	})
}

func workItemKnownString(v types.String) (string, bool) {
	if v.IsNull() || v.IsUnknown() {
		return "", false
	}
	return v.ValueString(), true
}

// fwExpandSystemFields builds the operations for the scalar system fields. prior is
// nil on create; on update a field is sent only when it changed (the title, state and
// paths are always sent, as they always were).
func fwExpandSystemFields(plan workItemModel, ops []webapi.JsonPatchOperation, prior *workItemModel) []webapi.JsonPatchOperation {
	// Order matters on a type change: the type goes first so the state is validated
	// against the new type.
	typeChanged := prior == nil || !plan.Type.Equal(prior.Type)
	if v, ok := workItemKnownString(plan.Type); ok && v != "" && typeChanged {
		ops = workItemAddField(ops, "System.WorkItemType", v)
	}
	for _, f := range []struct {
		field string
		value types.String
	}{
		{"System.Title", plan.Title},
		{"System.State", plan.State},
		{"System.AreaPath", plan.AreaPath},
		{"System.IterationPath", plan.IterationPath},
	} {
		if v, ok := workItemKnownString(f.value); ok && v != "" {
			ops = workItemAddField(ops, f.field, v)
		}
	}

	if prior == nil || !plan.Description.Equal(prior.Description) {
		ops = workItemAddField(ops, "System.Description", plan.Description.ValueString())
	}

	// Optional+Computed fields are written only when configured and changed.
	for _, f := range []struct {
		field        string
		plan, before types.String
	}{
		{"System.AssignedTo", plan.AssignedTo, priorString(prior, func(m *workItemModel) types.String { return m.AssignedTo })},
		{"System.BoardColumn", plan.BoardColumn, priorString(prior, func(m *workItemModel) types.String { return m.BoardColumn })},
		{"System.BoardLane", plan.BoardLane, priorString(prior, func(m *workItemModel) types.String { return m.BoardLane })},
	} {
		if v, ok := workItemKnownString(f.plan); ok && (prior == nil || !f.plan.Equal(f.before)) {
			ops = workItemAddField(ops, f.field, v)
		}
	}
	if !plan.BoardColumnDone.IsNull() && !plan.BoardColumnDone.IsUnknown() &&
		(prior == nil || !plan.BoardColumnDone.Equal(prior.BoardColumnDone)) {
		ops = workItemAddField(ops, "System.BoardColumnDone", plan.BoardColumnDone.ValueBool())
	}
	return ops
}

func priorString(prior *workItemModel, get func(*workItemModel) types.String) types.String {
	if prior == nil {
		return types.StringNull()
	}
	return get(prior)
}

// fwExpandCustomFields builds the operations for the deprecated custom_fields map.
func fwExpandCustomFields(plan workItemModel, ops []webapi.JsonPatchOperation) []webapi.JsonPatchOperation {
	if plan.CustomFields.IsNull() || plan.CustomFields.IsUnknown() {
		return ops
	}
	for name, val := range plan.CustomFields.Elements() {
		strVal, _ := val.(types.String)
		ops = workItemAddField(ops, customFieldsPrefix+name, strVal.ValueString())
	}
	return ops
}

// fwExpandAdditionalFieldsCreate builds the operations for additional_fields_json on
// create. A value that is not a JSON object is an error, never silently dropped.
func fwExpandAdditionalFieldsCreate(plan workItemModel, ops []webapi.JsonPatchOperation) ([]webapi.JsonPatchOperation, error) {
	if plan.AdditionalFieldsJSON.IsNull() || plan.AdditionalFieldsJSON.IsUnknown() {
		return ops, nil
	}
	raw := plan.AdditionalFieldsJSON.ValueString()
	if raw == "" {
		return ops, nil
	}
	var fields map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return ops, fmt.Errorf("additional_fields_json is not a JSON object: %w", err)
	}
	for name, value := range fields {
		ops = workItemAddField(ops, name, value)
	}
	return ops, nil
}

// fwExpandAdditionalFieldsUpdate performs the three-way diff (remove / replace / add)
// of additional_fields_json on update. serverFields is the work item as it is now.
func fwExpandAdditionalFieldsUpdate(plan, state workItemModel, serverFields map[string]interface{}, ops []webapi.JsonPatchOperation) ([]webapi.JsonPatchOperation, error) {
	if plan.AdditionalFieldsJSON.Equal(state.AdditionalFieldsJSON) {
		return ops, nil
	}
	oldFields, err := workItemParseFieldsObject(state.AdditionalFieldsJSON, "old")
	if err != nil {
		return ops, err
	}
	newFields, err := workItemParseFieldsObject(plan.AdditionalFieldsJSON, "new")
	if err != nil {
		return ops, err
	}

	for name := range oldFields {
		if _, ok := newFields[name]; !ok {
			ops = append(ops, webapi.JsonPatchOperation{
				Op:   &webapi.OperationValues.Remove,
				Path: converter.String("/fields/" + name),
			})
		}
	}
	for name, value := range newFields {
		op := &webapi.OperationValues.Add
		if _, onServer := serverFields[name]; onServer {
			op = &webapi.OperationValues.Replace
		}
		ops = append(ops, webapi.JsonPatchOperation{Op: op, Path: converter.String("/fields/" + name), Value: value})
	}
	return ops, nil
}

func workItemParseFieldsObject(v types.String, which string) (map[string]interface{}, error) {
	fields := make(map[string]interface{})
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return fields, nil
	}
	if err := json.Unmarshal([]byte(v.ValueString()), &fields); err != nil {
		return nil, fmt.Errorf("parsing %s additional_fields_json: %w", which, err)
	}
	return fields, nil
}

// fwExpandTags builds the operation for the tags set attribute.
func fwExpandTags(plan workItemModel, ops []webapi.JsonPatchOperation, op webapi.Operation) []webapi.JsonPatchOperation {
	var tagStr string
	if !plan.Tags.IsNull() && !plan.Tags.IsUnknown() {
		elems := plan.Tags.Elements()
		tags := make([]string, 0, len(elems))
		for _, e := range elems {
			s, _ := e.(types.String)
			tags = append(tags, s.ValueString())
		}
		tagStr = strings.Join(tags, workItemTagSeparator+" ")
	}
	return append(ops, webapi.JsonPatchOperation{
		Op:    &op,
		Path:  converter.String("/fields/System.Tags"),
		Value: tagStr,
	})
}
