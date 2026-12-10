//go:build (all || data_serviceendpoint_types) && !exclude_data_serviceendpoint_types

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const svcEpTypesEvidenceLabel = "acceptance-data-serviceendpoint-types"

// TestAccDataServiceEndpointTypes_catalogue reads the service connection type
// catalogue of the organisation through the data source, unfiltered and
// filtered by type and by scheme, and compares it with what the API returns.
func TestAccDataServiceEndpointTypes_catalogue(t *testing.T) {
	all := "data.betterado_serviceendpoint_types.all"
	one := "data.betterado_serviceendpoint_types.subversion"
	token := "data.betterado_serviceendpoint_types.token"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
data "betterado_serviceendpoint_types" "all" {}

data "betterado_serviceendpoint_types" "subversion" {
  type = "subversion"
}

data "betterado_serviceendpoint_types" "token" {
  scheme = "Token"
}
`,
				Check: resource.ComposeTestCheckFunc(
					checkSvcEpTypesMatchTheAPI(all),
					checkSvcEpTypesInclude(all, "subversion", "externalPythonDownloadFeed", "externalPythonUploadFeed"),
					checkSvcEpTypesSortedByName(all),

					resource.TestCheckResourceAttr(one, "types.#", "1"),
					resource.TestCheckResourceAttr(one, "types.0.name", "subversion"),
					resource.TestCheckResourceAttr(one, "types.0.display_name", "Subversion"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.#", "1"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.0.scheme", "UsernamePassword"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.0.input_descriptors.0.id", "username"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.0.input_descriptors.1.id", "password"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.0.input_descriptors.1.is_confidential", "true"),
					resource.TestCheckResourceAttr(one, "types.0.authentication_schemes.0.input_descriptors.1.input_mode", "passwordBox"),
					resource.TestCheckResourceAttr(one, "types.0.input_descriptors.#", "2"),
					resource.TestCheckResourceAttr(one, "types.0.input_descriptors.0.id", "acceptUntrustedCerts"),
					resource.TestCheckResourceAttr(one, "types.0.input_descriptors.0.data_type", "boolean"),
					resource.TestCheckResourceAttr(one, "types.0.input_descriptors.1.id", "realmName"),
					resource.TestCheckResourceAttr(one, "types.0.endpoint_url.display_name", "Subversion repository URL"),

					checkSvcEpTypesAllHaveScheme(token, "Token"),
					checkSvcEpTypesInclude(token, "externalPythonDownloadFeed", "externalPythonUploadFeed"),
				),
			},
		},
	})
}

// checkSvcEpTypesMatchTheAPI compares the data source with the catalogue the
// API returns (names, in order) and stores the API response as live evidence.
func checkSvcEpTypesMatchTheAPI(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("build client: %w", err)
		}
		found, err := clients.ServiceEndpointClient.GetServiceEndpointTypes(context.Background(), serviceendpoint.GetServiceEndpointTypesArgs{})
		if err != nil {
			return fmt.Errorf("listing service endpoint types: %w", err)
		}
		_ = testutils.CaptureLiveEvidence(svcEpTypesEvidenceLabel,
			os.Getenv("AZDO_ORG_SERVICE_URL")+"/_apis/serviceendpoint/types?api-version=7.1", found)

		want := make([]string, 0, len(*found))
		for _, t := range *found {
			if t.Name != nil {
				want = append(want, *t.Name)
			}
		}
		sort.Strings(want)
		got, err := svcEpTypesNames(s, node)
		if err != nil {
			return err
		}
		if len(want) == 0 {
			return fmt.Errorf("the API returned no service endpoint types")
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			return fmt.Errorf("the data source lists %v, the API returns %v", got, want)
		}
		return nil
	}
}

// svcEpTypesNames returns the names of the types in the data source, in order.
func svcEpTypesNames(s *terraform.State, node string) ([]string, error) {
	attrs, err := svcEpTypesAttributes(s, node)
	if err != nil {
		return nil, err
	}
	count, err := strconv.Atoi(attrs["types.#"])
	if err != nil {
		return nil, fmt.Errorf("%s has no types.# (%q)", node, attrs["types.#"])
	}
	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		names = append(names, attrs[fmt.Sprintf("types.%d.name", i)])
	}
	return names, nil
}

func svcEpTypesAttributes(s *terraform.State, node string) (map[string]string, error) {
	res, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	return res.Primary.Attributes, nil
}

func checkSvcEpTypesInclude(node string, wanted ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		names, err := svcEpTypesNames(s, node)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, n := range names {
			have[n] = true
		}
		for _, w := range wanted {
			if !have[w] {
				return fmt.Errorf("%s does not list the type %q (lists %v)", node, w, names)
			}
		}
		return nil
	}
}

func checkSvcEpTypesSortedByName(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		names, err := svcEpTypesNames(s, node)
		if err != nil {
			return err
		}
		if !sort.StringsAreSorted(names) {
			return fmt.Errorf("%s is not ordered by name: %v", node, names)
		}
		return nil
	}
}

// checkSvcEpTypesAllHaveScheme asserts that every listed type supports the scheme.
func checkSvcEpTypesAllHaveScheme(node, scheme string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, err := svcEpTypesAttributes(s, node)
		if err != nil {
			return err
		}
		count, err := strconv.Atoi(attrs["types.#"])
		if err != nil || count == 0 {
			return fmt.Errorf("%s lists no types (%q)", node, attrs["types.#"])
		}
		for i := 0; i < count; i++ {
			schemes, _ := strconv.Atoi(attrs[fmt.Sprintf("types.%d.authentication_schemes.#", i)])
			found := false
			for j := 0; j < schemes; j++ {
				if attrs[fmt.Sprintf("types.%d.authentication_schemes.%d.scheme", i, j)] == scheme {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("%s lists type %q without the scheme %q", node, attrs[fmt.Sprintf("types.%d.name", i)], scheme)
			}
		}
		return nil
	}
}
