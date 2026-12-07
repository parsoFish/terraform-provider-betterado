//go:build (all || data_release_definitions) && !exclude_data_release_definitions

package acceptancetests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const releaseDefinitionsListNode = "data.betterado_release_definitions.test"

// releaseDefinitionsStageLocals declares the one stage every definition of these tests carries: ADO
// requires both pre- and post-deploy approvals (VS402877) and a retention policy (VS402982).
const releaseDefinitionsStageLocals = `
locals {
  release_definitions_stage = [{
    name = "Production"
    rank = 1

    deploy_phase = [{
      name       = "Agent job"
      rank       = 1
      phase_type = "agentBasedDeployment"
    }]

    retention_policy = [{
      days_to_keep     = 30
      releases_to_keep = 3
      retain_build     = true
    }]

    pre_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]

    post_deploy_approval = [{
      approver = [{
        id           = "00000000-0000-0000-0000-000000000000"
        is_automated = true
        rank         = 1
      }]
    }]
  }]
}
`

// releaseDefinitionsCheckDestroyed asserts every release definition of the test is gone.
func releaseDefinitionsCheckDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_release_definition" {
			continue
		}
		err := testutils.EventuallyGone(func() error {
			def, err := getReleaseDefinitionFromResource(res)
			if err != nil {
				return nil //nolint:nilerr // the service answers a deleted definition with an error: gone
			}
			if def != nil && def.Id != nil {
				return fmt.Errorf("release definition %s still exists", res.Primary.ID)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// releaseDefinitionsCaptureEvidence records the live list response the data source was built from.
func releaseDefinitionsCaptureEvidence(resourceNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[resourceNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceNode)
		}
		def, err := getReleaseDefinitionFromResource(res)
		if err != nil {
			return fmt.Errorf("reading release definition %s back: %w", res.Primary.ID, err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions?api-version=7.1&searchText=%s&$expand=environments,artifacts,triggers,variables,tags,lastRelease",
			vsrmURL, res.Primary.Attributes["project_id"], res.Primary.Attributes["name"])
		_ = testutils.CaptureLiveEvidence("acceptance-data-release-definitions", url, def)
		return nil
	}
}

// TestAccDataReleaseDefinitionsList_attributes reads one definition back through the list
// and asserts every per-item attribute against what the resource wrote, then proves an
// update shows through the list.
func TestAccDataReleaseDefinitionsList_attributes(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionsCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionsAttributes(name, "first description", "1.0.0", fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.#", "1"),
					resource.TestCheckResourceAttrPair(releaseDefinitionsListNode, "release_definitions.0.id", "betterado_release_definition.test", "id"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.name", name),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.path", `\`),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.revision", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.description", "first description"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.release_name_format", "Rel-$(rev:r)"),
					resource.TestCheckResourceAttrSet(releaseDefinitionsListNode, "release_definitions.0.created_by"),
					resource.TestCheckResourceAttrSet(releaseDefinitionsListNode, "release_definitions.0.created_on"),
					resource.TestCheckResourceAttrSet(releaseDefinitionsListNode, "release_definitions.0.modified_by"),
					resource.TestCheckResourceAttrSet(releaseDefinitionsListNode, "release_definitions.0.modified_on"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.is_deleted", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.is_disabled", "false"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.source", "restApi"),
					// The definition's own tags are written through a separate route that no
					// resource of this provider drives yet, so the list reports an empty, expanded set.
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.tags.#", "0"),
					resource.TestCheckNoResourceAttr(releaseDefinitionsListNode, "release_definitions.0.last_release_id"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.environments.#", "1"),
					resource.TestCheckResourceAttrSet(releaseDefinitionsListNode, "release_definitions.0.environments.0.id"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.environments.0.name", "Production"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.environments.0.rank", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.artifacts.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.artifacts.0.alias", "_build"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.artifacts.0.type", "Build"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.artifacts.0.is_primary", "true"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.triggers.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.triggers.0.trigger_type", "artifactSource"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.variables.%", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.variables.APP_VERSION.value", "1.0.0"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.variables.SIGNING_KEY.is_secret", "true"),
					resource.TestCheckNoResourceAttr(releaseDefinitionsListNode, "release_definitions.0.variables.SIGNING_KEY.value"),
					resource.TestCheckNoResourceAttr(releaseDefinitionsListNode, "next_continuation_token"),
					releaseDefinitionsCaptureEvidence("betterado_release_definition.test"),
				),
			},
			// Idempotency: a re-plan produces no diff.
			{
				Config:             hclDataReleaseDefinitionsAttributes(name, "first description", "1.0.0", fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update: the list carries the new revision, description and variable value.
			{
				Config: hclDataReleaseDefinitionsAttributes(name, "second description", "2.0.0", fixture),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.#", "1"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.revision", "2"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.description", "second description"),
					resource.TestCheckResourceAttr(releaseDefinitionsListNode, "release_definitions.0.variables.APP_VERSION.value", "2.0.0"),
				),
			},
		},
	})
}

// TestAccDataReleaseDefinitionsList_paging reads three definitions one page at a time with
// top and continuation_token, then all at once, and proves the ordering and the paging agree.
func TestAccDataReleaseDefinitionsList_paging(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	prefix := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionsCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionsPaging(prefix, fixture),
				Check: resource.ComposeTestCheckFunc(
					// Every page of the walk is one definition, in name order.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.page1", "release_definitions.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.page1", "release_definitions.0.name", prefix+"-a"),
					resource.TestCheckResourceAttrSet("data.betterado_release_definitions.page1", "next_continuation_token"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.page2", "release_definitions.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.page2", "release_definitions.0.name", prefix+"-b"),
					resource.TestCheckResourceAttrSet("data.betterado_release_definitions.page2", "next_continuation_token"),
					// Without top every page is read and the whole set comes back.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.all", "release_definitions.#", "3"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.all", "release_definitions.0.name", prefix+"-c"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.all", "release_definitions.2.name", prefix+"-a"),
					resource.TestCheckNoResourceAttr("data.betterado_release_definitions.all", "next_continuation_token"),
					// Reading after the first page's token with no top reads the rest.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.rest", "release_definitions.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.rest", "release_definitions.0.name", prefix+"-b"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.rest", "release_definitions.1.name", prefix+"-c"),
				),
			},
			{
				Config:             hclDataReleaseDefinitionsPaging(prefix, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccDataReleaseDefinitionsList_filters exercises every input filter against two definitions
// that differ in artifact and name.
func TestAccDataReleaseDefinitionsList_filters(t *testing.T) {
	fixture := SharedReleaseFixture(t)
	prefix := testutils.GenerateResourceName()
	nameA, nameB := prefix+"-a", prefix+"-b"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             releaseDefinitionsCheckDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclDataReleaseDefinitionsFilters(prefix, fixture),
				Check: resource.ComposeTestCheckFunc(
					// name is search text: both match; exact name: one.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.search", "release_definitions.#", "2"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.exact", "release_definitions.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.exact", "release_definitions.0.name", nameA),
					// tag_filter keeps only definitions carrying the tag; none of these does.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.tagged", "release_definitions.#", "0"),
					// definition_id_filter keeps only the listed id.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.by_id", "release_definitions.#", "1"),
					resource.TestCheckResourceAttrPair("data.betterado_release_definitions.by_id", "release_definitions.0.id", "betterado_release_definition.b", "id"),
					// artifact_type and artifact_source_id keep the definition that has the artifact.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.by_artifact", "release_definitions.#", "1"),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.by_artifact", "release_definitions.0.name", nameA),
					// The service applies artifactType only together with artifactSourceId, so alone it is
					// merely accepted.
					resource.TestCheckResourceAttrSet("data.betterado_release_definitions.by_artifact_type", "id"),
					// expand = ["tags"] leaves the other collections unread, and so null.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.tags_only", "release_definitions.0.tags.#", "0"),
					resource.TestCheckNoResourceAttr("data.betterado_release_definitions.tags_only", "release_definitions.0.environments.#"),
					resource.TestCheckNoResourceAttr("data.betterado_release_definitions.tags_only", "release_definitions.0.variables.%"),
					// A live definition is not in the deleted list.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.deleted", "release_definitions.#", "0"),
					// query_order flips the order.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.descending", "release_definitions.0.name", nameB),
					resource.TestCheckResourceAttr("data.betterado_release_definitions.descending", "release_definitions.1.name", nameA),
					// property_filters and search_text_contains_folder_name are accepted by the service.
					resource.TestCheckResourceAttr("data.betterado_release_definitions.properties", "release_definitions.#", "2"),
					resource.TestCheckResourceAttrSet("data.betterado_release_definitions.folder", "id"),
				),
			},
			{
				Config:             hclDataReleaseDefinitionsFilters(prefix, fixture),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func hclDataReleaseDefinitionsAttributes(name, description, appVersion string, fixture SharedFixtureResult) string {
	return releaseDefinitionsStageLocals + fmt.Sprintf(`
resource "betterado_release_definition" "test" {
  name                = %[1]q
  project_id          = %[2]q
  description         = %[3]q
  release_name_format = "Rel-$(rev:r)"
  stages              = local.release_definitions_stage

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[5]d)
      project    = %[2]q
    }
  }]

  triggers = [{
    cd_artifact_trigger = [{
      artifact_alias = "_build"
    }]
  }]

  variables = {
    APP_VERSION = {
      value = %[4]q
    }
    SIGNING_KEY = {
      value     = "never-read-back"
      is_secret = true
    }
  }
}

data "betterado_release_definitions" "test" {
  project_id          = betterado_release_definition.test.project_id
  name                = %[1]q
  is_exact_name_match = true
  depends_on          = [betterado_release_definition.test]
}
`, name, fixture.ProjectID, description, appVersion, fixture.BuildDefinitionID)
}

func hclDataReleaseDefinitionsPaging(prefix string, fixture SharedFixtureResult) string {
	return releaseDefinitionsStageLocals + fmt.Sprintf(`
resource "betterado_release_definition" "a" {
  name       = %[3]q
  project_id = %[2]q
  stages     = local.release_definitions_stage
}

resource "betterado_release_definition" "b" {
  name       = %[4]q
  project_id = %[2]q
  stages     = local.release_definitions_stage
}

resource "betterado_release_definition" "c" {
  name       = %[5]q
  project_id = %[2]q
  stages     = local.release_definitions_stage
}

data "betterado_release_definitions" "page1" {
  project_id  = %[2]q
  name        = %[1]q
  query_order = "nameAscending"
  top         = 1
  depends_on  = [betterado_release_definition.a, betterado_release_definition.b, betterado_release_definition.c]
}

data "betterado_release_definitions" "page2" {
  project_id         = %[2]q
  name               = %[1]q
  query_order        = "nameAscending"
  top                = 1
  continuation_token = data.betterado_release_definitions.page1.next_continuation_token
}

data "betterado_release_definitions" "all" {
  project_id  = %[2]q
  name        = %[1]q
  query_order = "nameDescending"
  depends_on  = [betterado_release_definition.a, betterado_release_definition.b, betterado_release_definition.c]
}

data "betterado_release_definitions" "rest" {
  project_id         = %[2]q
  name               = %[1]q
  query_order        = "nameAscending"
  continuation_token = data.betterado_release_definitions.page1.next_continuation_token
}
`, prefix, fixture.ProjectID, prefix+"-a", prefix+"-b", prefix+"-c")
}

func hclDataReleaseDefinitionsFilters(prefix string, fixture SharedFixtureResult) string {
	return releaseDefinitionsStageLocals + fmt.Sprintf(`
resource "betterado_release_definition" "a" {
  name       = %[3]q
  project_id = %[2]q
  stages     = local.release_definitions_stage

  artifact = [{
    alias      = "_build"
    type       = "Build"
    is_primary = true

    definition_reference = {
      definition = tostring(%[5]d)
      project    = %[2]q
    }
  }]
}

resource "betterado_release_definition" "b" {
  name       = %[4]q
  project_id = %[2]q
  stages     = local.release_definitions_stage
}

data "betterado_release_definitions" "search" {
  project_id = %[2]q
  name       = %[1]q
  depends_on = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "exact" {
  project_id          = %[2]q
  name                = %[3]q
  is_exact_name_match = true
  depends_on          = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "tagged" {
  project_id = %[2]q
  name       = %[1]q
  tag_filter = [%[6]q]
  depends_on = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "by_id" {
  project_id           = %[2]q
  definition_id_filter = [tonumber(betterado_release_definition.b.id)]
}

data "betterado_release_definitions" "by_artifact" {
  project_id         = %[2]q
  name               = %[1]q
  artifact_type      = "Build"
  artifact_source_id = %[7]q
  depends_on         = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "by_artifact_type" {
  project_id    = %[2]q
  name          = %[1]q
  artifact_type = "Build"
  depends_on    = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "tags_only" {
  project_id = %[2]q
  name       = %[4]q
  expand     = ["tags"]
  depends_on = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "deleted" {
  project_id = %[2]q
  name       = %[1]q
  is_deleted = true
  depends_on = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "descending" {
  project_id  = %[2]q
  name        = %[1]q
  query_order = "nameDescending"
  depends_on  = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "properties" {
  project_id       = %[2]q
  name             = %[1]q
  property_filters = ["unused"]
  depends_on       = [betterado_release_definition.a, betterado_release_definition.b]
}

data "betterado_release_definitions" "folder" {
  project_id                       = %[2]q
  name                             = %[1]q
  search_text_contains_folder_name = true
  depends_on                       = [betterado_release_definition.a, betterado_release_definition.b]
}
`, prefix, fixture.ProjectID, prefix+"-a", prefix+"-b", fixture.BuildDefinitionID, prefix+"-tag",
		fmt.Sprintf("%s:%d", fixture.ProjectID, fixture.BuildDefinitionID))
}
