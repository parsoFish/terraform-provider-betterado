//go:build all || provider_framework

package provider_test

import (
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Rule 5 of AGENTS.md: an attribute that holds a credential is Sensitive and no
// data source returns a secret value. The check reads the same protocol schema
// as the schema contract and covers every resource and data source, nested
// attributes included. A block or a nested attribute that only groups others
// (authentication_token { token }) is not checked itself: the attributes inside
// it are, and those are where a value lives.

// secretNameSubstrings are the parts of an attribute name that say it holds a
// secret. secretNameWords are matched as a whole `_`-separated word, because
// "sas" and "pat" are inside many harmless words.
var (
	secretNameSubstrings = []string{
		"token", "secret", "password", "passphrase", "private_key", "privatekey", "certificate",
		"kubeconfig", "kube_config", "connection_string", "api_key", "apikey",
		"function_key", "access_key", "shared_key", "account_key", "principalkey",
	}
	secretNameWords = []string{"sas", "pat"}
)

func secretNamed(leaf string) bool {
	l := strings.ToLower(leaf)
	for _, s := range secretNameSubstrings {
		if strings.Contains(l, s) {
			return true
		}
	}
	for _, w := range strings.Split(l, "_") {
		for _, sw := range secretNameWords {
			if w == sw {
				return true
			}
		}
	}
	return false
}

// secretNameException lists an attribute that has a secret-like name and holds
// no secret. Type is a resource or data source type name, or "*". Path is
// matched with path.Match against the full attribute path, and, when it has no
// dot, against the last segment alone. Every entry needs a reason and must
// match something, so the list stays reviewed.
type secretNameException struct {
	Kind   string // resource, data_source or provider; "*" for any
	Type   string
	Path   string
	Reason string
}

func (x secretNameException) matches(e schemaContractEntry) bool {
	if x.Kind != "*" && x.Kind != e.Kind {
		return false
	}
	if x.Type != "*" && x.Type != e.TypeName {
		return false
	}
	if ok, _ := path.Match(x.Path, e.Path); ok {
		return true
	}
	if !strings.Contains(x.Path, ".") {
		leaf := e.Path[strings.LastIndex(e.Path, ".")+1:]
		ok, _ := path.Match(x.Path, leaf)
		return ok
	}
	return false
}

var secretNameExceptions = []secretNameException{
	{"*", "*", "*_path", "names a file path, not the content of the file"},
	{"*", "*", "*_file", "names a file, not the content of the file"},
	{"*", "*", "*_uri", "an address"},
	{"*", "*", "*_key_id", "the identifier half of a key pair (an AWS access key id); the secret half is its own attribute"},
	{"*", "*", "*_thumbprint", "a certificate thumbprint is public"},
	{"*", "*", "server_certificate_common_name", "the public common name of the server certificate to trust"},
	{"*", "*", "server_certificate_lookup", "how the server certificate is found (thumbprint or common name), not a certificate"},
	{"*", "*", "*access_token_fetching_method", "an enumeration that says how an access token is obtained"},
	{"*", "*", "*continuation_token", "a paging cursor of a list call, not a credential"},
	{"*", "*", "secret_protection_*", "status of the Advanced Security secret protection feature"},
	{"*", "betterado_oauth_app_registration", "secret_valid_to", "the expiry date of the registration's secret, not the secret"},
	{"*", "betterado_oauth_app_registration", "secret_version_id", "the identifier of the registration's secret version, not the secret"},
	{"*", "betterado_oauth_app_registrations", "registrations.secret_valid_to", "the expiry date of the registration's secret, not the secret"},
	{"*", "betterado_oauth_app_registrations", "registrations.secret_version_id", "the identifier of the registration's secret version, not the secret"},
	{"resource", "betterado_serviceendpoint_kubernetes", "secret_name", "the name of a Kubernetes secret object read back from the cluster, not its content"},
	{"data_source", "betterado_serviceendpoint_kubernetes", "secret_name", "the name of a Kubernetes secret object, not its content"},
	// Security namespace tokens are permission paths ("repoV2/<project>/<repo>"), not credentials.
	{"*", "betterado_security_acl", "token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_security_permissions", "token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_security_permission", "token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_security_namespace_token", "token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_security_access_control_lists", "token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_security_access_control_lists", "access_control_lists.token", "a security namespace token: the path a permission is set on"},
	{"*", "betterado_file_containers", "containers.security_token", "a security namespace token: the permission path of the container"},
}

// secretDataSourceException lists a data source attribute that has a secret
// name and is declared on purpose. It must be Sensitive, and the reason says
// why the data source may have it.
type secretDataSourceException struct {
	Type   string
	Path   string
	Reason string
}

var secretDataSourceExceptions = []secretDataSourceException{
	{"betterado_variable_group", "variable.secret_value", "declared Sensitive; Read never sets it (the service does not return a secret variable's value), so it is always empty"},
	{"betterado_build_definition", "variable.secret_value", "declared Sensitive; Read never sets it (the service does not return a secret variable's value), so it is always empty"},
	{"betterado_serviceendpoint_dockerregistry", "docker_password", "declared Sensitive; Read never sets it (the service does not return the password), so it is always null"},
	{"betterado_check_azure_function", "function_key", "declared Sensitive; Read sets it from the check's key input only when the service returns it"},
}

// secretNameViolations returns one message per breach of rule 5 in entries.
// It also returns which exceptions were used, so unused ones can be reported.
func secretNameViolations(entries []schemaContractEntry) (violations []string, usedGeneral, usedDataSource map[int]bool) {
	usedGeneral = map[int]bool{}
	usedDataSource = map[int]bool{}
	for _, e := range entries {
		if e.Path == schemaContractTypeLine || e.IsContainer() {
			continue
		}
		leaf := e.Path[strings.LastIndex(e.Path, ".")+1:]
		if !secretNamed(leaf) {
			continue
		}
		if e.Type == "bool" {
			continue // a flag cannot hold a secret (has_password, is_secret, share_secrets)
		}
		excepted := false
		for i, x := range secretNameExceptions {
			if x.matches(e) {
				usedGeneral[i] = true
				excepted = true
			}
		}
		if excepted {
			continue
		}
		if !e.Sensitive {
			violations = append(violations, e.Key()+" is named like a secret and is not Sensitive")
		}
		if e.Kind == schemaContractKindDataSource && e.Computed {
			found := false
			for i, x := range secretDataSourceExceptions {
				if x.Type == e.TypeName && x.Path == e.Path {
					usedDataSource[i] = true
					found = true
				}
			}
			if !found {
				violations = append(violations, e.Key()+" is a data source attribute that returns a secret and is not in secretDataSourceExceptions")
			}
		}
	}
	return violations, usedGeneral, usedDataSource
}

func TestFrameworkProvider_SecretNamedAttributesAreSensitiveEverywhere(t *testing.T) {
	violations, usedGeneral, usedDataSource := secretNameViolations(currentSchemaContract(t))
	assert.Empty(t, violations, "mark each Sensitive (and say in the changelog that an output exposing it must be marked sensitive), or, if it holds no secret, add it to secretNameExceptions with a reason")

	for i, x := range secretNameExceptions {
		assert.NotEmpty(t, strings.TrimSpace(x.Reason), "exception %v needs a reason", x)
		assert.True(t, usedGeneral[i], "secretNameExceptions[%d] (%s %s %s) matches no secret-named attribute: remove it", i, x.Kind, x.Type, x.Path)
	}
	index := indexSchemaContract(currentSchemaContract(t))
	for i, x := range secretDataSourceExceptions {
		assert.NotEmpty(t, strings.TrimSpace(x.Reason), "data source exception %v needs a reason", x)
		assert.True(t, usedDataSource[i], "secretDataSourceExceptions[%d] (%s %s) matches no attribute: remove it", i, x.Type, x.Path)
		e, ok := index[schemaContractKindDataSource+" "+x.Type+" "+x.Path]
		require.True(t, ok, "%s %s does not exist", x.Type, x.Path)
		assert.True(t, e.Sensitive, "%s %s is an excepted secret and must be Sensitive", x.Type, x.Path)
	}
}

func TestSecretNamed_RecognisesSecretNames(t *testing.T) {
	for _, name := range []string{
		"token", "authentication_token", "client_secret", "password", "docker_password", "passphrase", "private_key",
		"client_certificate", "kubeconfig", "kube_config", "connection_string", "api_key", "personal_access_token",
		"sas_token", "sas", "pat", "github_pat",
	} {
		assert.True(t, secretNamed(name), name)
	}
	for _, name := range []string{"name", "path", "pattern", "passive", "description", "public_key", "id", "display_name", "compass"} {
		assert.False(t, secretNamed(name), name)
	}
}

func TestSecretNameViolations_FlagsUnmarkedAndDataSourceSecrets(t *testing.T) {
	entries := []schemaContractEntry{
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "api_key", Type: "string", Optional: true},
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "has_password", Type: "bool", Computed: true},
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "nested.client_secret", Type: "string", Optional: true},
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "token_value", Type: "string", Computed: true},
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "marked_token", Type: "string", Optional: true, Sensitive: true},
		{Kind: schemaContractKindResource, TypeName: "betterado_widget", Path: "cert_block", Type: schemaContractTypeBlock},
		{Kind: schemaContractKindDataSource, TypeName: "betterado_widget", Path: "token", Type: "string", Computed: true, Sensitive: true},
		{Kind: schemaContractKindDataSource, TypeName: "betterado_widget", Path: "lookup_password", Type: "string", Required: true, Sensitive: true},
	}
	violations, _, _ := secretNameViolations(entries)
	assert.ElementsMatch(t, []string{
		"resource betterado_widget api_key is named like a secret and is not Sensitive",
		"resource betterado_widget nested.client_secret is named like a secret and is not Sensitive",
		"resource betterado_widget token_value is named like a secret and is not Sensitive",
		"data_source betterado_widget token is a data source attribute that returns a secret and is not in secretDataSourceExceptions",
	}, violations)
}
