package workitemtracking

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// iterationRootPath is the provider path of the project's root iteration.
const iterationRootPath = "/"

// iterationNameMaxLength is the longest name Azure DevOps accepts for a classification node.
const iterationNameMaxLength = 255

// iterationForbiddenNameChars are the characters a classification node name cannot contain.
const iterationForbiddenNameChars = `\/$?*:"&><#%|+`

// Attribute keys of an iteration node's dictionary.
const (
	iterationStartDateKey  = "startDate"
	iterationFinishDateKey = "finishDate"
)

// iterationParentPathRegexp matches "/" or an absolute path of non-empty segments: "/A/B".
var iterationParentPathRegexp = regexp.MustCompile(`^(/|(/[^/]+)+)$`)

// iterationValidateName returns a message when name is not a legal iteration name, or "".
func iterationValidateName(name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return "value must not be empty or whitespace"
	case len(name) > iterationNameMaxLength:
		return fmt.Sprintf("value must be at most %d characters", iterationNameMaxLength)
	case name == "." || name == "..":
		return `value must not be "." or ".."`
	case strings.ContainsAny(name, iterationForbiddenNameChars):
		return fmt.Sprintf("value must not contain any of %s", iterationForbiddenNameChars)
	}
	for _, r := range name {
		if r < 0x20 {
			return "value must not contain control characters"
		}
	}
	return ""
}

// iterationValidateParentPath returns a message when path is not "/" or an absolute
// slash-separated path of legal iteration names, or "".
func iterationValidateParentPath(path string) string {
	if !iterationParentPathRegexp.MatchString(path) {
		return `value must be "/" or an absolute path such as "/Release 1/Sprint 1" with no empty segments`
	}
	for _, segment := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if segment == "" {
			continue
		}
		if msg := iterationValidateName(segment); msg != "" {
			return fmt.Sprintf("path segment %q: %s", segment, msg)
		}
	}
	return ""
}

// iterationValidateDate returns a message when value is not an RFC 3339 timestamp in UTC in its
// canonical spelling, or "". One spelling per instant keeps the configured value equal to the
// state, so an offset or fractional form cannot diff against what the API reports.
func iterationValidateDate(value string) string {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil || t.UTC().Format(time.RFC3339) != value {
		return `value must be an RFC 3339 timestamp in UTC such as "2026-01-05T00:00:00Z"`
	}
	return ""
}

// iterationAPIPath converts a provider path ("/", "/A/B") to the path segment the
// classification node routes take ("", "A/B").
func iterationAPIPath(providerPath string) string {
	return strings.Trim(providerPath, "/")
}

// iterationJoinPath returns the provider path of the node called name under parent.
func iterationJoinPath(parent, name string) string {
	return strings.TrimSuffix(parent, "/") + "/" + name
}

// iterationParentOf returns the provider path of the parent of a node's provider path.
func iterationParentOf(fullPath string) string {
	idx := strings.LastIndex(fullPath, "/")
	if idx <= 0 {
		return iterationRootPath
	}
	return fullPath[:idx]
}

// iterationNodeIdentity is a classification node as the API reports it.
type iterationNodeIdentity struct {
	Identifier string
	NodeID     int64
	Name       string
	FullPath   string
	StartDate  string
	FinishDate string
}

// iterationIdentityOf extracts the identity and dates of an iteration node and fails
// when the API answered without a field the provider depends on. An absent date is "".
func iterationIdentityOf(node *workitemtracking.WorkItemClassificationNode) (iterationNodeIdentity, error) {
	if node == nil {
		return iterationNodeIdentity{}, fmt.Errorf("the API returned no iteration node")
	}
	if node.Identifier == nil || *node.Identifier == uuid.Nil {
		return iterationNodeIdentity{}, fmt.Errorf("the API returned an iteration node without an identifier")
	}
	if node.Id == nil {
		return iterationNodeIdentity{}, fmt.Errorf("the API returned an iteration node without an integer id")
	}
	if node.Name == nil || node.Path == nil {
		return iterationNodeIdentity{}, fmt.Errorf("the API returned an iteration node without a name or path")
	}
	return iterationNodeIdentity{
		Identifier: node.Identifier.String(),
		NodeID:     int64(*node.Id),
		Name:       *node.Name,
		FullPath:   classificationConvertNodePath(node.Path),
		StartDate:  iterationDateAttribute(node.Attributes, iterationStartDateKey),
		FinishDate: iterationDateAttribute(node.Attributes, iterationFinishDateKey),
	}, nil
}

// iterationDateAttribute returns the string form of a node attribute, or "" when absent or null.
func iterationDateAttribute(attrs *map[string]interface{}, key string) string {
	if attrs == nil {
		return ""
	}
	if s, ok := (*attrs)[key].(string); ok {
		return s
	}
	return ""
}

// iterationSameInstant reports whether two RFC 3339 timestamps denote the same instant.
// Two empty strings are the same; one empty and one not are not.
func iterationSameInstant(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return a == b
	}
	return ta.Equal(tb)
}

// iterationDateForState returns the string to keep in state for a date: the planned one when the
// API reports the same instant (so a configured "+02:00" offset does not diff against the API's
// UTC form), otherwise what the API reports.
func iterationDateForState(planned, reported string) string {
	if iterationSameInstant(planned, reported) {
		return planned
	}
	return reported
}

// iterationAttributesBody builds the attribute dictionary to send. An empty date is sent as null,
// which clears it on the node.
func iterationAttributesBody(start, finish string) *map[string]interface{} {
	body := map[string]interface{}{iterationStartDateKey: nil, iterationFinishDateKey: nil}
	if start != "" {
		body[iterationStartDateKey] = start
	}
	if finish != "" {
		body[iterationFinishDateKey] = finish
	}
	return &body
}
