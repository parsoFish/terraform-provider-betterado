package core

import (
	"encoding/json"
	"strconv"
	"strings"

	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
)

// projectPropertiesSystemPrefix is the name prefix of the properties the
// service owns (process template, source-control flags, team count, default
// team). They are read-only, so betterado_project_properties never manages them.
const projectPropertiesSystemPrefix = "System."

// projectPropertyValueString renders a property value as the string Terraform
// holds. The service returns strings for the values written here, but its own
// properties can be numbers or booleans.
func projectPropertyValueString(v interface{}) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

// projectPropertiesToMap turns the service's property list into a name to value map.
func projectPropertiesToMap(props *[]adocore.ProjectProperty) map[string]string {
	out := map[string]string{}
	if props == nil {
		return out
	}
	for _, p := range *props {
		if p.Name == nil {
			continue
		}
		out[*p.Name] = projectPropertyValueString(p.Value)
	}
	return out
}

// projectPropertiesIsManageable reports whether betterado_project_properties may
// own the property: it is neither one of the service's System.* properties nor a
// project tag (those belong to betterado_project_tags).
func projectPropertiesIsManageable(name string) bool {
	return !strings.HasPrefix(strings.ToLower(name), strings.ToLower(projectPropertiesSystemPrefix)) &&
		!strings.HasPrefix(strings.ToLower(name), strings.ToLower(projectTagsKeyPrefix))
}

// projectPropertiesFold returns the properties keyed by lower-cased name: the service treats
// property names case-insensitively and keeps the casing it first stored.
func projectPropertiesFold(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[strings.ToLower(k)] = v
	}
	return out
}

// projectPropertiesLowerKeys returns the sorted lower-cased names of m.
func projectPropertiesLowerKeys(m map[string]string) []string {
	return sortedKeys(projectPropertiesFold(m))
}
