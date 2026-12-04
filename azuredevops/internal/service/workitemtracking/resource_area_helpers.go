package workitemtracking

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// areaRootPath is the provider path of the project's root area.
const areaRootPath = "/"

// areaNameMaxLength is the longest name Azure DevOps accepts for a classification node.
const areaNameMaxLength = 255

// areaForbiddenNameChars are the characters a classification node name cannot contain.
const areaForbiddenNameChars = `\/$?*:"&><#%|+`

// areaParentPathRegexp matches "/" or an absolute path of non-empty segments: "/A/B".
var areaParentPathRegexp = regexp.MustCompile(`^(/|(/[^/]+)+)$`)

// areaValidateName returns a message when name is not a legal area name, or "".
func areaValidateName(name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return "value must not be empty or whitespace"
	case len(name) > areaNameMaxLength:
		return fmt.Sprintf("value must be at most %d characters", areaNameMaxLength)
	case name == "." || name == "..":
		return `value must not be "." or ".."`
	case strings.ContainsAny(name, areaForbiddenNameChars):
		return fmt.Sprintf("value must not contain any of %s", areaForbiddenNameChars)
	}
	for _, r := range name {
		if r < 0x20 {
			return "value must not contain control characters"
		}
	}
	return ""
}

// areaValidateParentPath returns a message when path is not "/" or an absolute
// slash-separated path of legal area names, or "".
func areaValidateParentPath(path string) string {
	if !areaParentPathRegexp.MatchString(path) {
		return `value must be "/" or an absolute path such as "/Team/Sub" with no empty segments`
	}
	for _, segment := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if segment == "" {
			continue
		}
		if msg := areaValidateName(segment); msg != "" {
			return fmt.Sprintf("path segment %q: %s", segment, msg)
		}
	}
	return ""
}

// areaAPIPath converts a provider path ("/", "/A/B") to the path segment the
// classification node routes take ("", "A/B").
func areaAPIPath(providerPath string) string {
	return strings.Trim(providerPath, "/")
}

// areaJoinPath returns the provider path of the node called name under parent.
func areaJoinPath(parent, name string) string {
	return strings.TrimSuffix(parent, "/") + "/" + name
}

// areaParentOf returns the provider path of the parent of a node's provider path.
func areaParentOf(fullPath string) string {
	idx := strings.LastIndex(fullPath, "/")
	if idx <= 0 {
		return areaRootPath
	}
	return fullPath[:idx]
}

// areaNodeIdentity is the identity of a classification node as the API reports it.
type areaNodeIdentity struct {
	Identifier string
	NodeID     int64
	Name       string
	FullPath   string
}

// areaIdentityOf extracts the identity of an area node and fails when the API
// answered without a field the provider depends on.
func areaIdentityOf(node *workitemtracking.WorkItemClassificationNode) (areaNodeIdentity, error) {
	if node == nil {
		return areaNodeIdentity{}, fmt.Errorf("the API returned no area node")
	}
	if node.Identifier == nil || *node.Identifier == uuid.Nil {
		return areaNodeIdentity{}, fmt.Errorf("the API returned an area node without an identifier")
	}
	if node.Id == nil {
		return areaNodeIdentity{}, fmt.Errorf("the API returned an area node without an integer id")
	}
	if node.Name == nil || node.Path == nil {
		return areaNodeIdentity{}, fmt.Errorf("the API returned an area node without a name or path")
	}
	return areaNodeIdentity{
		Identifier: node.Identifier.String(),
		NodeID:     int64(*node.Id),
		Name:       *node.Name,
		FullPath:   classificationConvertNodePath(node.Path),
	}, nil
}
