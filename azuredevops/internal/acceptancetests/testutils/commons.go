package testutils

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdosdk "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	internalprovider "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/provider"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// initialized once, so it can be shared by each acceptance test
var provider = azuredevops.Provider()

// GetProvider returns the azuredevops provider
func GetProvider() *schema.Provider {
	return provider
}

// providerMetaOnce guards the one-time population of the SDKv2 provider singleton's
// Meta. The SDKv2 provider serves no resources and is never configured by a test
// run, so without this every check helper that reads GetProvider().Meta() would
// find nil. PreCheck fills it with a client built from the same credentials the
// framework provider uses.
var providerMetaOnce sync.Once

func ensureProviderMeta(t *testing.T) {
	t.Helper()
	var metaErr error
	providerMetaOnce.Do(func() {
		c, err := GetDirectClient()
		if err != nil {
			metaErr = err
			return
		}
		provider.SetMeta(c)
	})
	if metaErr != nil {
		t.Fatalf("building the API client for check helpers: %v", metaErr)
	}
	if provider.Meta() == nil {
		t.Fatalf("the API client for check helpers was not built (an earlier test's setup failed)")
	}
}

// GetDirectClient builds an AggregatedClient directly from AZDO env vars.
// Used by CheckDestroy and evidence helpers in tests that use
// ProtoV6ProviderFactories (mux), where the SDKv2 provider singleton's Meta()
// is not populated and would be nil.
func GetDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(azdosdk.NewAuthProviderPAT(pat), orgURL)
}

func GetSDKv2ProviderFactories() map[string]func() (*schema.Provider, error) {
	return map[string]func() (*schema.Provider, error){
		//nolint:unparam
		"betterado": func() (*schema.Provider, error) {
			return GetProvider(), nil
		},
	}
}

// GetProviders returns a map of all providers needed for the project
func GetProviders() map[string]*schema.Provider {
	return map[string]*schema.Provider{
		"betterado": GetProvider(),
	}
}

// GetMuxProviderFactories returns a ProtoV6ProviderFactories map that serves the
// pure framework provider. The mux layer has been removed as part of the
// mux-free cutover (WI-4); all resources are now served by the framework provider.
func GetMuxProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"betterado": providerserver.NewProtocol6WithError(internalprovider.NewFrameworkProvider("test")),
	}
}

// ComputeProjectQualifiedResourceImportID returns a function that can be used to construct an import ID of a resource
// that has an import ID in the following form: <project ID>/<resource ID>
func ComputeProjectQualifiedResourceImportID(resourceNode string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceNode]
		if !ok {
			return "", fmt.Errorf("Resource node not found: %s", resourceNode)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["project_id"], rs.Primary.Attributes["id"]), nil
	}
}

// PreCheck checks that the requisite environment variables are set. It first
// loads the project's secrets.env (the first-class forge live-validation creds
// file) so the tests are self-sufficient — they do not depend on the exact env
// the runner (forge / CI / shell) injects. Already-exported vars still win.
func PreCheck(t *testing.T, additionalEnvVars *[]string) {
	loadSecretsEnv()

	requiredEnvVars := []string{
		"AZDO_ORG_SERVICE_URL",
		"AZDO_PERSONAL_ACCESS_TOKEN",
	}
	if additionalEnvVars != nil {
		requiredEnvVars = append(requiredEnvVars, *additionalEnvVars...)
	}
	missing := false
	for _, variable := range requiredEnvVars {
		if _, ok := os.LookupEnv(variable); !ok {
			missing = true
			t.Errorf("`%s` must be set for this acceptance test — export it, or add it under this exact name to secrets.env at the repo root!", variable)
		}
	}
	if missing {
		t.Fatalf("Live acceptance creds missing. Put AZDO_ORG_SERVICE_URL + AZDO_PERSONAL_ACCESS_TOKEN in secrets.env (the project's gitignored live-creds file, using these canonical names) or the shell env.")
	}
	ensureProviderMeta(t)
}

// RunTagEnvVar names an optional environment variable holding a short tag that is
// placed in every generated fixture name ("test-acc-<tag>-<random>"). Concurrent
// acceptance runs against one organisation each set their own tag, so a run can
// find, and remove, exactly the fixtures it left behind.
const RunTagEnvVar = "AZDO_TEST_RUN_TAG"

// fixtureNamePrefix is the constant prefix of every generated fixture name.
const fixtureNamePrefix = "test-acc-"

// runTagRE bounds the tag so tagged names stay short and unambiguous.
var runTagRE = regexp.MustCompile(`^[a-z0-9]{1,8}$`)

// GenerateResourceName generates a random name with a constant prefix, useful for
// acceptance tests. When RunTagEnvVar is set the tag follows the prefix; a tag that
// is not 1-8 lowercase alphanumerics is a setup error and panics rather than
// producing names no cleanup would recognise.
func GenerateResourceName() string {
	random := acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	tag := os.Getenv(RunTagEnvVar)
	if tag == "" {
		return fixtureNamePrefix + random
	}
	if !runTagRE.MatchString(tag) {
		panic(fmt.Sprintf("%s must be 1-8 lowercase letters or digits, got %q", RunTagEnvVar, tag))
	}
	return fixtureNamePrefix + tag + "-" + random
}

// CheckNestedKeyExistsWithValue checks if a property exists with a certain value in an instance state
func CheckNestedKeyExistsWithValue(tfNode string, propertyName string, propertyValue string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rootModule := s.RootModule()
		resource, ok := rootModule.Resources[tfNode]
		if !ok {
			return fmt.Errorf("Did not find a project in the TF state")
		}

		is := resource.Primary
		if is == nil {
			return fmt.Errorf("No primary instance: %s in %s", tfNode, rootModule.Path)
		}
		if !containsPropertyWithValue(is.Attributes, propertyName, propertyValue) {
			return fmt.Errorf("%s does not contain a pool with %s %s", tfNode, propertyName, propertyValue)
		}
		return nil
	}
}

func containsPropertyWithValue(m map[string]string, property string, value string) bool {
	for k, v := range m {
		if v == value && k[strings.LastIndex(k, ".")+1:] == property {
			return true
		}
	}
	return false
}

func RunTestsInSequence(t *testing.T, tests map[string]map[string]func(t *testing.T)) {
	for group, m := range tests {
		m := m
		t.Run(group, func(t *testing.T) {
			for name, tc := range m {
				tc := tc
				t.Run(name, func(t *testing.T) {
					tc(t)
				})
			}
		})
	}
}

// TestCheckAttr returns a TestCheckFunc that checks the attribute value at key using a predicate function
func TestCheckAttr(addr, key string, fn func(string) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("resource %s not found", addr)
		}
		v, ok := rs.Primary.Attributes[key]
		if !ok {
			return fmt.Errorf("attribute %s not found", key)
		}
		return fn(v)
	}
}

// TestCheckAttrGreaterThan returns a TestCheckFunc that checks that the attribute value at key is greater than count
func TestCheckAttrGreaterThan(addr, key string, count int) resource.TestCheckFunc {
	return TestCheckAttr(addr, key, func(v string) error {
		actualCount, err := converter.ASCIIToIntPtr(v)
		if err != nil {
			return err
		}
		if *actualCount <= count {
			return fmt.Errorf("expected %s to be greater than %d, got %d", key, count, *actualCount)
		}
		return nil
	})
}
