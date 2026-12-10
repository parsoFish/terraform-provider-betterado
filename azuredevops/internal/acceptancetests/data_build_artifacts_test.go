//go:build (all || data_build_artifacts) && !exclude_data_build_artifacts

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const buildArtifactsRunVar = "build03_artifacts_run"

func hclBuildArtifactsDataSource(repoName, pipelineName string) string {
	return build03AccRepoRunHCL(repoName, pipelineName, buildArtifactsRunVar, false) + `
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_artifacts_run
}
`
}

func hclBuildArtifactsDataSourceByName(repoName, pipelineName, name string) string {
	return build03AccRepoRunHCL(repoName, pipelineName, buildArtifactsRunVar, false) + fmt.Sprintf(`
data "betterado_build_artifacts" "test" {
  project_id = data.betterado_project.fixture.id
  build_id   = var.build03_artifacts_run
  name       = %q
}
`, name)
}

// TestAccBuildArtifactsDataSource_basic creates a repository with a pipeline definition that
// publishes one artifact, a pipeline on it that runs when created, and waits for the completed
// run. It reads the run's artifacts and compares every field with the API's own list, reads the
// artifact by name and compares it with the API's GetArtifact, and checks that a name no
// artifact carries fails with the service's "not found".
func TestAccBuildArtifactsDataSource_basic(t *testing.T) {
	build03AccFixtureEnabled(t)
	repo := testutils.GenerateResourceName()
	pipeline := testutils.GenerateResourceName()
	var run build03AccRun
	tf := "data.betterado_build_artifacts.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkBuild03AccPipelinesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: build03AccRepoRunHCL(repo, pipeline, buildArtifactsRunVar, false),
				Check: resource.ComposeTestCheckFunc(
					build03AccAwaitRun(t, buildArtifactsRunVar, &run),
					checkBuild03AccRunSucceeded(&run),
				),
			},
			{
				Config: hclBuildArtifactsDataSource(repo, pipeline),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrPtr(tf, "build_id", &run.BuildIDText),
					resource.TestCheckResourceAttr(tf, "artifacts.#", "1"),
					resource.TestCheckResourceAttr(tf, "artifacts.0.name", build03AccArtifactName),
					resource.TestCheckResourceAttrSet(tf, "artifacts.0.id"),
					resource.TestCheckResourceAttrSet(tf, "artifacts.0.resource_type"),
					resource.TestCheckResourceAttrSet(tf, "artifacts.0.download_url"),
					checkBuildArtifactsMatchAPI(tf, &run, ""),
				),
			},
			{
				Config:             hclBuildArtifactsDataSource(repo, pipeline),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildArtifactsDataSourceByName(repo, pipeline, build03AccArtifactName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "artifacts.#", "1"),
					resource.TestCheckResourceAttr(tf, "artifacts.0.name", build03AccArtifactName),
					resource.TestCheckResourceAttrSet(tf, "artifacts.0.download_url"),
					checkBuildArtifactsMatchAPI(tf, &run, build03AccArtifactName),
				),
			},
			{
				Config:      hclBuildArtifactsDataSourceByName(repo, pipeline, "no-such-artifact"),
				ExpectError: regexp.MustCompile(`(?s)Build artifact not found.*no-such-artifact`),
			},
		},
	})
}

// checkBuildArtifactsMatchAPI compares every artifact the data source returns with the API's own
// answer: its list (GetArtifacts), or, when name is set, the one artifact GetArtifact returns by
// name. The run must have at least one artifact.
func checkBuildArtifactsMatchAPI(tfNode string, run *build03AccRun, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		var want []build.BuildArtifact
		evidenceURL := fmt.Sprintf("%s/%s/_apis/build/builds/%d/artifacts", build03AccOrgURL(), SharedFixtureProjectName, run.BuildID)
		if name == "" {
			list, listErr := clients.BuildClient.GetArtifacts(context.Background(), build.GetArtifactsArgs{
				Project: converter.String(SharedFixtureProjectName),
				BuildId: converter.Int(run.BuildID),
			})
			if listErr != nil {
				return fmt.Errorf("reading the artifacts of build %d: %w", run.BuildID, listErr)
			}
			_ = testutils.CaptureLiveEvidence("acceptance-data-build-artifacts", evidenceURL+"?api-version=7.1", list)
			if list != nil {
				want = *list
			}
		} else {
			one, getErr := clients.BuildClient.GetArtifact(context.Background(), build.GetArtifactArgs{
				Project:      converter.String(SharedFixtureProjectName),
				BuildId:      converter.Int(run.BuildID),
				ArtifactName: converter.String(name),
			})
			if getErr != nil {
				return fmt.Errorf("reading artifact %q of build %d: %w", name, run.BuildID, getErr)
			}
			if one != nil {
				want = []build.BuildArtifact{*one}
			}
		}
		if len(want) == 0 {
			return fmt.Errorf("build %d has no artifact in the API: the fixture pipeline should have published %q", run.BuildID, build03AccArtifactName)
		}
		count, err := build03AccAttr(s, tfNode, "artifacts.#")
		if err != nil {
			return err
		}
		if got := fmt.Sprint(len(want)); count != got {
			return fmt.Errorf("artifacts.# is %s, the API lists %s", count, got)
		}
		for i, art := range want {
			if err := checkBuildArtifactRow(s, tfNode, i, art); err != nil {
				return err
			}
		}
		return nil
	}
}

// checkBuildArtifactRow compares artifacts.<i> in state with one API artifact.
func checkBuildArtifactRow(s *terraform.State, tfNode string, i int, art build.BuildArtifact) error {
	pairs := map[string]string{}
	if art.Id != nil {
		pairs["id"] = strconv.Itoa(*art.Id)
	}
	if art.Name != nil {
		pairs["name"] = *art.Name
	}
	if art.Source != nil {
		pairs["source"] = *art.Source
	}
	if res := art.Resource; res != nil {
		if res.Type != nil {
			pairs["resource_type"] = *res.Type
		}
		if res.Data != nil {
			pairs["resource_data"] = *res.Data
		}
		if res.DownloadUrl != nil {
			pairs["download_url"] = *res.DownloadUrl
		}
		if res.Url != nil {
			pairs["resource_url"] = *res.Url
		}
		if res.Properties != nil {
			for k, v := range *res.Properties {
				pairs["properties."+k] = v
			}
		}
	}
	for attr, want := range pairs {
		got, err := build03AccAttr(s, tfNode, fmt.Sprintf("artifacts.%d.%s", i, attr))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("artifacts.%d.%s is %q, the API says %q", i, attr, got, want)
		}
	}
	for _, required := range []string{"id", "name", "resource_type", "download_url"} {
		if pairs[required] == "" {
			return fmt.Errorf("the API artifact %d has no %s", i, required)
		}
	}
	return nil
}
