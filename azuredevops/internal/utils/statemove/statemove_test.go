//go:build all || utils || statemove

package statemove

import "testing"

func TestIsThisProvider(t *testing.T) {
	for address, want := range map[string]bool{
		"registry.terraform.io/parsoFish/betterado":   true,
		"registry.terraform.io/parsofish/betterado":   true,
		"registry.opentofu.org/parsoFish/betterado":   true,
		"mirror.example.com/parsoFish/betterado":      true,
		"registry.terraform.io/hashicorp/betterado":   false,
		"registry.terraform.io/parsoFish/azuredevops": false,
		"registry.terraform.io/microsoft/azuredevops": false,
		"parsoFish/betterado":                         false,
		"betterado":                                   false,
		"":                                            false,
	} {
		if got := IsThisProvider(address); got != want {
			t.Errorf("IsThisProvider(%q) = %t, want %t", address, got, want)
		}
	}
}
