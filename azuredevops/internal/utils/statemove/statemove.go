// Package statemove holds what the resources that accept a Terraform `moved` block from another
// resource type share.
package statemove

import "strings"

const (
	// providerNamespace and providerType name this provider in the registry:
	// registry.terraform.io/parsoFish/betterado.
	providerNamespace = "parsoFish"
	providerType      = "betterado"
)

// IsThisProvider reports whether address, the provider address Terraform sends with a move
// request (HOSTNAME/NAMESPACE/TYPE), names this provider. The hostname is not compared, as the
// framework's documentation recommends, so a registry mirror or OpenTofu's registry still match.
// A type of another provider, or a provider of another namespace, is not this provider.
func IsThisProvider(address string) bool {
	parts := strings.Split(address, "/")
	if len(parts) != 3 {
		return false
	}
	return strings.EqualFold(parts[1], providerNamespace) && strings.EqualFold(parts[2], providerType)
}
