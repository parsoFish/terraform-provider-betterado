package tfhelper

import (
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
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
