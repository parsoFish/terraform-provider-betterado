//go:build (all || data_secure_file) && !exclude_data_secure_file

package acceptancetests

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

func hclSecureFileDataSources(name, content string) string {
	return hclSecureFile(name, content, `  allow_access   = true
  properties = {
    purpose = "lookup"
  }`) + `
data "betterado_secure_file" "by_name" {
  project_id = data.betterado_project.fixture.id
  name       = betterado_secure_file.test.name
}

data "betterado_secure_file" "by_id" {
  project_id = data.betterado_project.fixture.id
  id         = betterado_secure_file.test.id
}
`
}

// TestAccSecureFileDataSource_lookup finds an uploaded secure file by name and by id.
func TestAccSecureFileDataSource_lookup(t *testing.T) {
	name := testutils.GenerateResourceName()
	content := secureFileContent("secure file data source content")
	res := "betterado_secure_file.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkSecureFileDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclSecureFileDataSources(name, content),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.betterado_secure_file.by_name", "id", res, "id"),
					resource.TestCheckResourceAttr("data.betterado_secure_file.by_name", "name", name),
					resource.TestCheckResourceAttr("data.betterado_secure_file.by_name", "allow_access", "true"),
					resource.TestCheckResourceAttr("data.betterado_secure_file.by_name", "properties.purpose", "lookup"),
					resource.TestCheckResourceAttrPair("data.betterado_secure_file.by_name", "created_by", res, "created_by"),
					resource.TestCheckResourceAttrPair("data.betterado_secure_file.by_name", "created_on", res, "created_on"),
					resource.TestCheckResourceAttrSet("data.betterado_secure_file.by_name", "modified_by"),
					resource.TestCheckResourceAttrSet("data.betterado_secure_file.by_name", "modified_on"),
					resource.TestCheckResourceAttrPair("data.betterado_secure_file.by_id", "name", res, "name"),
					resource.TestCheckResourceAttr("data.betterado_secure_file.by_id", "allow_access", "true"),
					resource.TestCheckResourceAttr("data.betterado_secure_file.by_id", "properties.purpose", "lookup"),
				),
			},
			{
				Config:             hclSecureFileDataSources(name, content),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccSecureFileDataSource_notFound fails clearly for a name no file carries.
func TestAccSecureFileDataSource_notFound(t *testing.T) {
	missing := testutils.GenerateResourceName()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %q
}

data "betterado_secure_file" "missing" {
  project_id = data.betterado_project.fixture.id
  name       = %q
}
`, SharedFixtureProjectName, missing),
				ExpectError: regexp.MustCompile(`Secure file not found`),
			},
		},
	})
}
