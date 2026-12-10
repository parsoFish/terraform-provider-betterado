//go:build (all || data_agent_packages) && !exclude_data_agent_packages

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/agentpackages"
)

const (
	agentPackagesTFNode   = "data.betterado_agent_packages.test"
	agentPackagesPlatform = "linux-x64"
)

func hclAgentPackagesDataSource(attrs string) string {
	return fmt.Sprintf(`
data "betterado_agent_packages" "test" {
%s
}
`, attrs)
}

// agentPackagesLiveVersions lists the versions the service serves for a
// platform, newest first, straight from the API.
func agentPackagesLiveVersions(platform string) ([]string, error) {
	clients, err := testutils.GetDirectClient()
	if err != nil {
		return nil, err
	}
	packageType := "agent"
	list, err := clients.AgentPackagesClient.GetPackages(context.Background(), agentpackages.GetPackagesArgs{PackageType: &packageType, Platform: &platform})
	if err != nil {
		return nil, err
	}
	versions := make([]string, 0, len(*list))
	for _, p := range *list {
		v := p.Version
		versions = append(versions, fmt.Sprintf("%d.%d.%d", *v.Major, *v.Minor, *v.Patch))
	}
	return versions, nil
}

// agentPackagesCheckReadBack asserts the first package of the data source
// equals what the service serves for the platform, and records the evidence.
func agentPackagesCheckReadBack(platform string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		packageType := "agent"
		list, err := clients.AgentPackagesClient.GetPackages(context.Background(), agentpackages.GetPackagesArgs{PackageType: &packageType, Platform: &platform})
		if err != nil {
			return fmt.Errorf("reading %s packages: %w", platform, err)
		}
		if len(*list) == 0 {
			return fmt.Errorf("the service lists no %s packages", platform)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		url := fmt.Sprintf("%s/_apis/distributedtask/packages/agent?platform=%s&api-version=7.1-preview.2", orgURL, platform)
		_ = testutils.CaptureLiveEvidence("acceptance-data-agent-packages", url, list)

		want := (*list)[0]
		got := s.RootModule().Resources[agentPackagesTFNode].Primary.Attributes
		checks := map[string]string{
			"packages.0.type":         *want.Type,
			"packages.0.platform":     *want.Platform,
			"packages.0.download_url": *want.DownloadUrl,
			"packages.0.hash_value":   *want.HashValue,
			"packages.0.filename":     *want.Filename,
			"packages.0.info_url":     *want.InfoUrl,
			"packages.0.created_on":   want.CreatedOn.Time.UTC().Format(time.RFC3339),
			"packages.0.version":      fmt.Sprintf("%d.%d.%d", *want.Version.Major, *want.Version.Minor, *want.Version.Patch),
		}
		for attr, expected := range checks {
			if got[attr] != expected {
				return fmt.Errorf("%s: state has %q, the service serves %q", attr, got[attr], expected)
			}
		}
		return nil
	}
}

func TestAccAgentPackagesDataSource_everyPlatform(t *testing.T) {
	cfg := hclAgentPackagesDataSource("")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(agentPackagesTFNode, "id", "agent"),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "package_type", "agent"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.#"),
					resource.TestCheckTypeSetElemNestedAttrs(agentPackagesTFNode, "packages.*", map[string]string{"platform": "win-x64", "type": "agent"}),
					resource.TestCheckTypeSetElemNestedAttrs(agentPackagesTFNode, "packages.*", map[string]string{"platform": agentPackagesPlatform, "type": "agent"}),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.version"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.download_url"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.hash_value"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.filename"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.info_url"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.created_on"),
				),
			},
			// Idempotency: no perpetual diff
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccAgentPackagesDataSource_byPlatform(t *testing.T) {
	cfg := hclAgentPackagesDataSource(fmt.Sprintf("  platform = %q", agentPackagesPlatform))
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(agentPackagesTFNode, "id", "agent/"+agentPackagesPlatform),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "platform", agentPackagesPlatform),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.0.type", "agent"),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.0.platform", agentPackagesPlatform),
					resource.TestMatchResourceAttr(agentPackagesTFNode, "packages.0.version", regexp.MustCompile(`^\d+\.\d+\.\d+$`)),
					resource.TestMatchResourceAttr(agentPackagesTFNode, "packages.0.filename", regexp.MustCompile(`^vsts-agent-linux-x64-.*\.tar\.gz$`)),
					resource.TestMatchResourceAttr(agentPackagesTFNode, "packages.0.created_on", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`)),
					agentPackagesCheckReadBack(agentPackagesPlatform),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccAgentPackagesDataSource_byVersion(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	testutils.PreCheck(t, nil)
	// Pick a version the service serves right now, not a hard-coded one; the
	// newest is first, so ask for an older one: the answer is then not simply
	// the head of the list.
	versions, err := agentPackagesLiveVersions(agentPackagesPlatform)
	if err != nil || len(versions) < 2 {
		t.Fatalf("need at least two served %s versions: %v (%v)", agentPackagesPlatform, versions, err)
	}
	version := versions[1]
	cfg := hclAgentPackagesDataSource(fmt.Sprintf("  platform = %q\n  version  = %q", agentPackagesPlatform, version))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				// A version the service does not serve is an error, never an empty result.
				Config:      hclAgentPackagesDataSource("  platform = \"linux-x64\"\n  version  = \"0.0.1\""),
				ExpectError: regexp.MustCompile(`(?s)Error reading agent package.*not found`),
			},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(agentPackagesTFNode, "id", "agent/"+agentPackagesPlatform+"/"+version),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.#", "1"),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.0.version", version),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.0.platform", agentPackagesPlatform),
					resource.TestCheckResourceAttr(agentPackagesTFNode, "packages.0.filename", "vsts-agent-"+agentPackagesPlatform+"-"+version+".tar.gz"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.download_url"),
					resource.TestCheckResourceAttrSet(agentPackagesTFNode, "packages.0.hash_value"),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccAgentPackagesDataSource_versionNeedsPlatform(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      hclAgentPackagesDataSource(`  version = "5.282.0"`),
				ExpectError: regexp.MustCompile(`(?s)platform`),
			},
			{
				Config:      hclAgentPackagesDataSource(`  platform = "linux-x64"` + "\n" + `  version  = "latest"`),
				ExpectError: regexp.MustCompile(`major\.minor\.patch`),
			},
		},
	})
}
