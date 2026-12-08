package tfhelper

import (
	"fmt"
	"strings"
)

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
