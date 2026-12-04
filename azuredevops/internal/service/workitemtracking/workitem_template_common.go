package workitemtracking

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witTemplateGoneTypeKey is the type key of the 400 answer for a template that does not exist (it is not a 404).
const witTemplateGoneTypeKey = "WorkItemTemplateNotFoundException"

// witTemplateGone reports whether the error says the template does not exist.
func witTemplateGone(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, witTemplateGoneTypeKey)
}

// witTemplateFields are the template attributes the resource and the data source share.
type witTemplateFields struct {
	Name             types.String
	Description      types.String
	WorkItemTypeName types.String
	Fields           types.Map
}

// witTemplateFlatten converts a template from the API. A template the service
// returns without a description has an empty one. A template without fields
// reads back as null when emptyAsNull is set and as an empty map otherwise: the
// resource sets it while its `fields` is null, so an unset `fields` and
// `fields = {}` both read back as they were written.
func witTemplateFlatten(t *workitemtracking.WorkItemTemplate, emptyAsNull bool) (witTemplateFields, diag.Diagnostics) {
	var diags diag.Diagnostics
	if t == nil || t.Id == nil {
		diags.AddError("Invalid work item template", "the API returned a template without an id")
		return witTemplateFields{}, diags
	}
	out := witTemplateFields{
		Name:             types.StringValue(witTemplateString(t.Name)),
		Description:      types.StringValue(witTemplateString(t.Description)),
		WorkItemTypeName: types.StringValue(witTemplateString(t.WorkItemTypeName)),
	}
	values := map[string]attr.Value{}
	if t.Fields != nil {
		for k, v := range *t.Fields {
			values[k] = types.StringValue(v)
		}
	}
	if len(values) == 0 && emptyAsNull {
		out.Fields = types.MapNull(types.StringType)
		return out, diags
	}
	fields, mapDiags := types.MapValue(types.StringType, values)
	diags.Append(mapDiags...)
	out.Fields = fields
	return out, diags
}

func witTemplateString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// witTemplateExpand builds the request body of a create or replace.
func witTemplateExpand(ctx context.Context, name, description, workItemType string, fields types.Map) (*workitemtracking.WorkItemTemplate, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := map[string]string{}
	if !fields.IsNull() && !fields.IsUnknown() {
		diags.Append(fields.ElementsAs(ctx, &values, false)...)
	}
	return &workitemtracking.WorkItemTemplate{
		Name:             &name,
		Description:      &description,
		WorkItemTypeName: &workItemType,
		Fields:           &values,
	}, diags
}

// witTemplateParseImportID splits "<project id>/<team id>/<template id>".
func witTemplateParseImportID(id string) (project, team, templateID string, err error) {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", "", fmt.Errorf("expected \"<project id>/<team id>/<template id>\", got %q", id)
	}
	return parts[0], parts[1], parts[2], nil
}
