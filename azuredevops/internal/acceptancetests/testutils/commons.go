package testutils

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdosdk "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// checkClient is the API client the check helpers (CheckDestroy, CheckExists and
// the read-back helpers) read through GetCheckClient. It is built once per test
// process by PreCheck, from the same credentials the framework provider uses.
var (
	checkClient     *client.AggregatedClient
	checkClientOnce sync.Once
	checkClientErr  error
)

// GetCheckClient returns the client PreCheck built for the check helpers, or
// nil when no PreCheck has run in this process.
func GetCheckClient() *client.AggregatedClient {
	return checkClient
}

func ensureCheckClient(t *testing.T) {
	t.Helper()
	checkClientOnce.Do(func() {
		checkClient, checkClientErr = GetDirectClient()
	})
	if checkClientErr != nil {
		t.Fatalf("building the API client for check helpers: %v", checkClientErr)
	}
	if checkClient == nil {
		t.Fatalf("the API client for check helpers was not built (an earlier test's setup failed)")
	}
}

// GetDirectClient builds an AggregatedClient directly from AZDO env vars.
// Used by CheckDestroy and read-back helpers, which run outside the provider
// process the framework test harness starts.
func GetDirectClient() (*client.AggregatedClient, error) {
	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	return client.GetAzdoClient(checkContext(), azdosdk.NewAuthProviderPAT(pat), orgURL)
}

// GetMuxProviderFactories returns a ProtoV6ProviderFactories map that serves the
// pure framework provider. The mux layer has been removed as part of the
// mux-free cutover (WI-4); all resources are now served by the framework provider.
// It is GetProviderFactories under its older name, project pool included.
func GetMuxProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return GetProviderFactories()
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
	ensureCheckClient(t)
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

// checkContext is the context of a CheckDestroy, read-back or fixture helper.
// No context.Background() call is needed elsewhere in these helpers: they run
// after Terraform has finished its request, so there is no request context to
// carry, and nothing here is bounded by a resource timeout.
func checkContext() context.Context {
	return context.Background()
}
