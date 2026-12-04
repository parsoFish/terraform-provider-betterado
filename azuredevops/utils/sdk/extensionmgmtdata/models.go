package extensionmgmtdata

import (
	"encoding/json"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
)

// Document is one extension data-store document exactly as the service sent it:
// a JSON object that carries the caller's own properties plus the reserved
// "id" and "__etag" members. It is kept raw so no number or property is
// reshaped on the way through.
type Document = json.RawMessage

// ExtensionPolicy is the effective extension permission of a user
// (GET _apis/extensionmanagement/policies/{userId}). The fork's SDK has no
// model for it.
type ExtensionPolicy struct {
	// Display name of the user.
	DisplayName *string `json:"displayName,omitempty"`
	// What the user may do with extensions.
	Permissions *ExtensionPolicyPermissions `json:"permissions,omitempty"`
	// Id of the user.
	UserID *string `json:"userId,omitempty"`
}

// ExtensionPolicyPermissions holds the install and request permission levels.
type ExtensionPolicyPermissions struct {
	// Level of permission to install extensions (for example "all" or "none").
	Install *string `json:"install,omitempty"`
	// Level of permission to request extensions (for example "all" or "none").
	Request *string `json:"request,omitempty"`
}

// The remaining payloads reuse the SDK models; these aliases keep the client's
// surface in one place.
type (
	ExtensionAuditLog      = extensionmanagement.ExtensionAuditLog
	ExtensionAuthorization = extensionmanagement.ExtensionAuthorization
	RequestedExtension     = extensionmanagement.RequestedExtension
)
