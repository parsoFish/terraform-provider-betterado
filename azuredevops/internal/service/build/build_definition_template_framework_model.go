package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// buildDefinitionTemplateModel is the state shape of betterado_build_definition_template and of its
// data source. `name` is Optional+Computed because the data source can look a template up by it.
type buildDefinitionTemplateModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Name               types.String `tfsdk:"name"`
	Description        types.String `tfsdk:"description"`
	Category           types.String `tfsdk:"category"`
	DefaultHostedQueue types.String `tfsdk:"default_hosted_queue"`
	IconTaskID         types.String `tfsdk:"icon_task_id"`
	Icons              types.Map    `tfsdk:"icons"`
	CanDelete          types.Bool   `tfsdk:"can_delete"`
	Template           types.String `tfsdk:"template"`
}

// buildDefinitionTemplateFlatten sets every field the API reports on the model except `template`,
// which the caller decides (see buildDefinitionTemplateBody).
func buildDefinitionTemplateFlatten(t *build.BuildDefinitionTemplate, m *buildDefinitionTemplateModel) error {
	m.ID = types.StringPointerValue(t.Id)
	m.Name = types.StringPointerValue(t.Name)
	m.Description = types.StringValue(derefOr(t.Description))
	m.Category = types.StringPointerValue(t.Category)
	m.DefaultHostedQueue = types.StringPointerValue(t.DefaultHostedQueue)
	m.CanDelete = types.BoolPointerValue(t.CanDelete)
	m.IconTaskID = types.StringNull()
	if t.IconTaskId != nil {
		m.IconTaskID = types.StringValue(t.IconTaskId.String())
	}
	icons := map[string]attr.Value{}
	if t.Icons != nil {
		for k, v := range *t.Icons {
			icons[k] = types.StringValue(v)
		}
	}
	iconMap, diags := types.MapValue(types.StringType, icons)
	if diags.HasError() {
		return fmt.Errorf("building the icon map: %s", diags)
	}
	m.Icons = iconMap
	return nil
}

func derefOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// buildDefinitionTemplateBodyJSON renders the template's build definition as JSON.
func buildDefinitionTemplateBodyJSON(t *build.BuildDefinitionTemplate) (string, error) {
	if t.Template == nil {
		return "{}", nil
	}
	raw, err := json.Marshal(t.Template)
	if err != nil {
		return "", fmt.Errorf("encoding the template body: %w", err)
	}
	return string(raw), nil
}

// buildDefinitionTemplateParseBody parses the `template` attribute into a build definition. Keys the
// build definition model does not have are rejected: they would be silently dropped on the way out.
func buildDefinitionTemplateParseBody(raw string) (*build.BuildDefinition, error) {
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	var def build.BuildDefinition
	if err := dec.Decode(&def); err != nil {
		return nil, fmt.Errorf("the template is not a valid build definition JSON object: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("the template has data after the JSON object")
	}
	return &def, nil
}

// buildDefinitionTemplateBody decides what `template` holds after a read. When everything the
// current value sets is still served (the service fills in defaults, which are not drift), the
// current value is kept so the plan stays empty; otherwise the served body replaces it.
func buildDefinitionTemplateBody(current types.String, t *build.BuildDefinitionTemplate) (types.String, error) {
	served, err := buildDefinitionTemplateBodyJSON(t)
	if err != nil {
		return types.StringNull(), err
	}
	if current.IsNull() || current.IsUnknown() || current.ValueString() == "" {
		return types.StringValue(served), nil
	}
	var want, got any
	// A current value that is not JSON cannot be what the service serves: the served body replaces it.
	if json.Unmarshal([]byte(current.ValueString()), &want) == nil {
		if err := json.Unmarshal([]byte(served), &got); err != nil {
			return types.StringNull(), fmt.Errorf("decoding the served template: %w", err)
		}
		if buildDefinitionTemplateJSONSubset(want, got) {
			return current, nil
		}
	}
	return types.StringValue(served), nil
}

// buildDefinitionTemplateJSONSubset reports whether everything in want is present in got. An empty
// object, empty list or null in want also matches a value the service leaves out.
func buildDefinitionTemplateJSONSubset(want, got any) bool {
	switch w := want.(type) {
	case nil:
		return true
	case map[string]any:
		g, _ := got.(map[string]any)
		for k, wv := range w {
			gv, ok := g[k]
			if !ok {
				if buildDefinitionTemplateJSONEmpty(wv) {
					continue
				}
				return false
			}
			if !buildDefinitionTemplateJSONSubset(wv, gv) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok {
			return len(w) == 0
		}
		if len(g) != len(w) {
			return false
		}
		for i := range w {
			if !buildDefinitionTemplateJSONSubset(w[i], g[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(want, got)
	}
}

func buildDefinitionTemplateJSONEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case map[string]any:
		return len(x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}
