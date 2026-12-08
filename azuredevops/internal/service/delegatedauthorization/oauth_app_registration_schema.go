package delegatedauthorization

import "regexp"

// oauthAppRegistrationUUIDPattern matches the text form of a UUID.
var oauthAppRegistrationUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
