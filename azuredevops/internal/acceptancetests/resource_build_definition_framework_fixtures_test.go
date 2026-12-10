//go:build all || resource_build_definition_framework

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// buildDefinitionFixture is the minimum a build definition needs: the persistent shared project
// and one throwaway Git repository inside it (removed with t.Cleanup).
type buildDefinitionFixture struct {
	ProjectID string
	RepoID    string
	RepoName  string
}

func newBuildDefinitionFixture(t *testing.T) buildDefinitionFixture {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live fixture")
	}
	testutils.PreCheck(t, nil)
	clients, err := getDirectClient()
	if err != nil {
		t.Fatalf("newBuildDefinitionFixture: client: %v", err)
	}
	project := resolveOrCreateFixtureProject(t, clients)
	projectID := project.Id.String()
	repo := createFixtureRepo(t, clients, projectID, testutils.GenerateResourceName())
	repoUUID, err := uuid.Parse(repo.Id.String())
	if err != nil {
		t.Fatalf("newBuildDefinitionFixture: repo id: %v", err)
	}
	t.Cleanup(func() {
		if err := clients.GitReposClient.DeleteRepository(context.Background(), git.DeleteRepositoryArgs{RepositoryId: &repoUUID}); err != nil {
			t.Logf("fixture cleanup: DeleteRepository(%s): %v", repoUUID, err)
		}
	})
	return buildDefinitionFixture{ProjectID: projectID, RepoID: repo.Id.String(), RepoName: *repo.Name}
}

// checkBuildDefinitionsDestroyed verifies through the API that no build definition the test
// created is still served. The service can return a deleted definition for a few seconds, so each
// lookup is retried until it reports not-found; any other API error is returned, never read as "gone".
func checkBuildDefinitionsDestroyed(projectID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getDirectClient()
		if err != nil {
			return fmt.Errorf("checkBuildDefinitionsDestroyed: build client: %w", err)
		}
		for _, rs := range s.RootModule().Resources {
			if rs.Type != "betterado_build_definition" {
				continue
			}
			defID, err := strconv.Atoi(rs.Primary.Attributes["id"])
			if err != nil {
				return fmt.Errorf("checkBuildDefinitionsDestroyed: bad id %q: %w", rs.Primary.Attributes["id"], err)
			}
			if err := testutils.EventuallyGone(func() error {
				_, apiErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{
					Project:      &projectID,
					DefinitionId: &defID,
				})
				if apiErr == nil {
					return fmt.Errorf("build definition (id: %d) still exists after destroy", defID)
				}
				if utils.ResponseWasNotFound(apiErr) {
					return nil
				}
				return fmt.Errorf("looking up build definition (id: %d): %w", defID, apiErr)
			}); err != nil {
				return err
			}
		}
		return nil
	}
}

// captureBuildDefinitionEvidence GETs the definition live and persists it as demo evidence.
// Best-effort: a capture failure never fails the test.
func captureBuildDefinitionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		defID, err := strconv.Atoi(res.Primary.Attributes["id"])
		if err != nil || projectID == "" {
			return nil
		}
		clients, err := getDirectClient()
		if err != nil {
			return nil
		}
		def, apiErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{Project: &projectID, DefinitionId: &defID})
		if apiErr != nil || def == nil {
			return nil
		}
		apiURL := fmt.Sprintf("%s/%s/_apis/build/definitions/%d?api-version=7.1",
			strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, defID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-build-definition", apiURL, def)
		return nil
	}
}

// checkBuildDefinitionAPI reads the definition back from the service and lets the caller assert on it.
func checkBuildDefinitionAPI(tfNode string, assert func(def *build.BuildDefinition) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		projectID := res.Primary.Attributes["project_id"]
		defID, err := strconv.Atoi(res.Primary.Attributes["id"])
		if err != nil {
			return fmt.Errorf("bad id %q: %w", res.Primary.Attributes["id"], err)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		def, apiErr := clients.BuildClient.GetDefinition(context.Background(), build.GetDefinitionArgs{Project: &projectID, DefinitionId: &defID})
		if apiErr != nil {
			return fmt.Errorf("reading definition %d: %w", defID, apiErr)
		}
		return assert(def)
	}
}
