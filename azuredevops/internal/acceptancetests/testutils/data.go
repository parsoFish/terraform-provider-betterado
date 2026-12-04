package testutils

import (
	"fmt"
	"regexp"
	"strings"
)

// requiresImportMessage is what Azure DevOps answers to a second service
// endpoint with an existing name. The provider reports it as the detail of
// "Error creating service endpoint", and Terraform wraps the detail at about
// 78 columns, so every space of the message may be a line break plus indent.
const requiresImportMessage = "Service connection with name %[1]s already exists. Only a user having Administrator/User role permissions on service connection %[1]s can see it."

// RequiresImportError matches the error of creating a service endpoint whose
// name is already taken, however Terraform wrapped the text.
func RequiresImportError(resourceName string) *regexp.Regexp {
	message := regexp.QuoteMeta(fmt.Sprintf(requiresImportMessage, resourceName))
	message = strings.ReplaceAll(message, " ", `\s+`)
	return regexp.MustCompile(`(?s)Error creating service endpoint.*` + message)
}
