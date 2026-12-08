package tfhelper

import (
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"

	"github.com/hashicorp/go-uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func HashString(s string) int {
	v := int(crc32.ChecksumIEEE([]byte(s)))
	if v >= 0 {
		return v
	}
	if -v >= 0 {
		return -v
	}
	// v == MinInt
	return 0
}

func ParseGitRepoBranchID(id string) (string, string, error) {
	return parseTwoPartID(id, ":", "repositoryID:branchName")
}

func parseTwoPartID(id, sep, want string) (string, string, error) {
	parts := strings.SplitN(id, sep, 2)
	if len(parts) != 2 || strings.EqualFold(parts[0], "") || strings.EqualFold(parts[1], "") {
		return "", "", fmt.Errorf("unexpected format of ID (%s), expected %s", id, want)
	}
	return parts[0], parts[1], nil
}

// ParseImportedID parse the imported int Id from the terraform import
func ParseImportedID(id string) (string, int, error) {
	parts := strings.SplitN(id, "/", 2)
	if len(parts) != 2 || strings.EqualFold(parts[0], "") || strings.EqualFold(parts[1], "") {
		return "", 0, fmt.Errorf("unexpected format of ID (%s), expected projectid/resourceId", id)
	}
	project := parts[0]
	resourceID, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", 0, fmt.Errorf("error expected a number but got: %+v", err)
	}
	return project, resourceID, nil
}

// ParseImportedName parse the imported Id (Name) from the terraform import.
// The expected format of id should consist of two parts separated by /, i.e. <part1>/<part2>
func ParseImportedName(id string, expectedFormat string) (string, string, error) {
	parts := strings.SplitN(id, "/", 2)
	if len(parts) != 2 || strings.EqualFold(parts[0], "") || strings.EqualFold(parts[1], "") {
		return "", "", fmt.Errorf("unexpected format of ID (%s), expected %s", id, expectedFormat)
	}
	part1 := parts[0]
	part2 := parts[1]

	return part1, part2, nil
}

// ParseImportedNameParts parses an imported ID into the expected number of parts separated by /.
// Returns an error if the ID doesn't have exactly the expected number of non-empty parts.
func ParseImportedNameParts(id string, expectedFormat string, expectedParts int) ([]string, error) {
	parts := strings.SplitN(id, "/", expectedParts)
	if len(parts) != expectedParts {
		return nil, fmt.Errorf("unexpected format of ID (%s), expected %s", id, expectedFormat)
	}
	for i, part := range parts {
		if strings.TrimSpace(part) == "" {
			return nil, fmt.Errorf("unexpected format of ID (%s), part %d is empty, expected %s", id, i, expectedFormat)
		}
	}
	return parts, nil
}

// ParseImportedUUID parse the imported uuid from the terraform import
func ParseImportedUUID(id string) (string, string, error) {
	parts := strings.SplitN(id, "/", 2)
	if len(parts) != 2 || strings.EqualFold(parts[0], "") || strings.EqualFold(parts[1], "") {
		return "", "", fmt.Errorf("unexpected format of ID (%s), expected projectid/resourceId", id)
	}
	project := parts[0]
	_, err := uuid.ParseUUID(parts[1])
	if err != nil {
		return "", "", fmt.Errorf("%s isn't a valid UUID", parts[1])
	}
	return project, parts[1], nil
}

// ExpandStringList expand an array of interface into array of string
func ExpandStringList(d []interface{}) []string {
	vs := make([]string, 0, len(d))
	for _, v := range d {
		val, ok := v.(string)
		if ok && val != "" {
			vs = append(vs, v.(string))
		}
	}
	return vs
}

// Get real project ID
func GetRealProjectId(projectNameOrID string, meta interface{}) (string, error) {
	// If request params is project name, try get the project ID
	if _, err := uuid.ParseUUID(projectNameOrID); err != nil {
		clients := meta.(*client.AggregatedClient)
		project, err := clients.CoreClient.GetProject(clients.Ctx, core.GetProjectArgs{
			ProjectId:           &projectNameOrID,
			IncludeCapabilities: converter.Bool(true),
			IncludeHistory:      converter.Bool(false),
		})
		if err != nil {
			return "", fmt.Errorf("Failed to get the project with specified projectNameOrID: %s , %+v", projectNameOrID, err)
		}
		return project.Id.String(), nil
	}
	return projectNameOrID, nil
}
