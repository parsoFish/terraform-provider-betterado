//go:build all || provider_framework

package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	frameworkprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every provider attribute that carries a credential is sensitive.
func TestFrameworkProvider_CredentialAttributesAreSensitive(t *testing.T) {
	var resp provider.SchemaResponse
	frameworkprovider.NewFrameworkProvider("test").Schema(context.Background(), provider.SchemaRequest{}, &resp)
	attrs := resp.Schema.Attributes

	for _, name := range []string{
		"personal_access_token",
		"client_certificate",
		"client_certificate_password",
		"client_secret",
		"oidc_request_token",
		"oidc_token",
	} {
		a, ok := attrs[name]
		require.True(t, ok, "provider schema must have %s", name)
		assert.True(t, a.IsSensitive(), name)
	}
}

// A new provider attribute whose name says it holds a token, secret, password
// or certificate must be marked sensitive unless it only names a file, a path,
// a URL or an id.
func TestFrameworkProvider_SecretNamedAttributesAreSensitive(t *testing.T) {
	var resp provider.SchemaResponse
	frameworkprovider.NewFrameworkProvider("test").Schema(context.Background(), provider.SchemaRequest{}, &resp)

	for name, a := range resp.Schema.Attributes {
		secretNamed := false
		for _, word := range []string{"token", "secret", "password", "certificate"} {
			secretNamed = secretNamed || strings.Contains(name, word)
		}
		reference := false
		for _, suffix := range []string{"_path", "_url", "_id", "_ids"} {
			reference = reference || strings.HasSuffix(name, suffix)
		}
		if secretNamed && !reference {
			assert.True(t, a.IsSensitive(), name)
		}
	}
}
