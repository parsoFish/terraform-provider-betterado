package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	endpointRemovedAddress = "betterado_serviceendpoint_generic_git.test"
	gitRepoNode            = "betterado_git_repository.test"
	gitForkNode            = "betterado_git_repository.fork"
	gitPublicRepo          = "https://github.com/parsoFish/terraform-provider-betterado.git"
)

// importRepoByID returns the import id of a repository: the bare repository UUID.
func importRepoByID(node string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return "", fmt.Errorf("%s not found in state", node)
		}
		return rs.Primary.ID, nil
	}
}

// getGitRepoWithParent reads a repository by id with its fork parent.
func getGitRepoWithParent(s *terraform.State, node string) (*git.GitRepository, error) {
	rs, ok := s.RootModule().Resources[node]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", node)
	}
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("building direct client: %w", err)
	}
	return clients.GitReposClient.GetRepositoryWithParent(context.Background(), git.GetRepositoryWithParentArgs{
		RepositoryId:  converter.String(rs.Primary.ID),
		IncludeParent: converter.Bool(true),
		Project:       converter.String(rs.Primary.Attributes["project_id"]),
	})
}

// checkGitRepoComputedFields compares the computed attributes of the repository in state
// with what the service returns.
func checkGitRepoComputedFields(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repo, err := getGitRepoWithParent(s, node)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[node].Primary.Attributes
		if repo.Project == nil || repo.Project.Name == nil {
			return fmt.Errorf("the service returned no project name for the repository")
		}
		if got := attrs["project_name"]; got != *repo.Project.Name {
			return fmt.Errorf("project_name = %q, the service says %q", got, *repo.Project.Name)
		}
		if got, want := attrs["is_in_maintenance"], strconv.FormatBool(converter.ToBool(repo.IsInMaintenance, false)); got != want {
			return fmt.Errorf("is_in_maintenance = %q, the service says %q", got, want)
		}
		// dev.azure.com returns no validRemoteUrls for a repository; the state must agree with
		// whatever the service returns, element by element.
		var validURLs []string
		if repo.ValidRemoteUrls != nil {
			validURLs = *repo.ValidRemoteUrls
		}
		if got, want := attrs["valid_remote_urls.#"], strconv.Itoa(len(validURLs)); got != want {
			return fmt.Errorf("valid_remote_urls.# = %q, the service says %q", got, want)
		}
		for i, u := range validURLs {
			if got := attrs[fmt.Sprintf("valid_remote_urls.%d", i)]; got != u {
				return fmt.Errorf("valid_remote_urls.%d = %q, the service says %q", i, got, u)
			}
		}
		_ = testutils.CaptureLiveEvidence("acceptance-resource-git_repository-computed",
			fmt.Sprintf("%s/_apis/git/repositories/%s?includeParent=true", os.Getenv("AZDO_ORG_SERVICE_URL"), repo.Id), repo)
		return nil
	}
}

// checkGitForkParent compares the parent of the fork in state with the service and the parent node.
func checkGitForkParent(forkNode, parentNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		repo, err := getGitRepoWithParent(s, forkNode)
		if err != nil {
			return err
		}
		if repo.ParentRepository == nil || repo.ParentRepository.Id == nil {
			return fmt.Errorf("the service reports no parent for the fork")
		}
		parent := s.RootModule().Resources[parentNode].Primary
		if repo.ParentRepository.Id.String() != parent.ID {
			return fmt.Errorf("the service reports parent %s, expected %s", repo.ParentRepository.Id, parent.ID)
		}
		attrs := s.RootModule().Resources[forkNode].Primary.Attributes
		for attr, want := range map[string]string{
			"parent_repository_id":           parent.ID,
			"parent_repository.id":           parent.ID,
			"parent_repository.name":         parent.Attributes["name"],
			"parent_repository.project_id":   parent.Attributes["project_id"],
			"parent_repository.project_name": parent.Attributes["project_name"],
			"parent_repository.remote_url":   converter.ToString(repo.ParentRepository.RemoteUrl, ""),
			"parent_repository.ssh_url":      converter.ToString(repo.ParentRepository.SshUrl, ""),
		} {
			if want == "" {
				return fmt.Errorf("expected value for %s is empty", attr)
			}
			if attrs[attr] != want {
				return fmt.Errorf("%s = %q, expected %q", attr, attrs[attr], want)
			}
		}
		return nil
	}
}

func TestAccGitRepository_computedFields(t *testing.T) {
	name := testutils.GenerateResourceName()
	renamed := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryBasic(name, "Clean"),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(name),
					resource.TestCheckResourceAttr(gitRepoNode, "project_name", SharedFixtureProjectName),
					resource.TestCheckResourceAttr(gitRepoNode, "is_in_maintenance", "false"),
					resource.TestCheckResourceAttrSet(gitRepoNode, "valid_remote_urls.#"),
					resource.TestCheckNoResourceAttr(gitRepoNode, "parent_repository_id"),
					resource.TestCheckNoResourceAttr(gitRepoNode, "parent_repository.id"),
					checkGitRepoComputedFields(gitRepoNode),
				),
			},
			{
				Config:             hclGitRepositoryBasic(name, "Clean"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// the clone URLs carry the repository name, so a rename changes them
				Config: hclGitRepositoryBasic(renamed, "Clean"),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(renamed),
					resource.TestCheckResourceAttr(gitRepoNode, "name", renamed),
					resource.TestMatchResourceAttr(gitRepoNode, "remote_url", regexp.MustCompile(regexp.QuoteMeta(renamed)+"$")),
					checkGitRepoComputedFields(gitRepoNode),
				),
			},
			{
				// import by the bare repository id: the project is learned from the service
				ResourceName:            gitRepoNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"initialization", "size"}, // the service recomputes size after the write
				ImportStateIdFunc:       importRepoByID(gitRepoNode),
			},
		},
	})
}

func TestAccGitRepository_forkParent(t *testing.T) {
	parentName := testutils.GenerateResourceName()
	forkName := testutils.GenerateResourceName()
	otherName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryFork(parentName, forkName, otherName, "test"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitForkNode, "is_fork", "true"),
					checkGitForkParent(gitForkNode, gitRepoNode),
				),
			},
			{
				Config:             hclGitRepositoryFork(parentName, forkName, otherName, "test"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// a fork cannot be re-parented in place: another parent replaces the repository
				Config: hclGitRepositoryFork(parentName, forkName, otherName, "other"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(gitForkNode, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitForkNode, "is_fork", "true"),
					checkGitForkParent(gitForkNode, "betterado_git_repository.other"),
				),
			},
			{
				// an imported fork reports its parent
				ResourceName:            gitForkNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"initialization", "size"}, // the service recomputes size after the write
				ImportStateIdFunc:       importRepoByID(gitForkNode),
			},
		},
	})
}

func TestAccGitRepository_forkSourceRef(t *testing.T) {
	parentName := testutils.GenerateResourceName()
	forkName := testutils.GenerateResourceName()
	fullForkName := testutils.GenerateResourceName()
	branchName := "dev-" + strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryForkSourceRef(parentName, forkName, fullForkName, branchName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitForkNode, "is_fork", "true"),
					resource.TestCheckResourceAttr(gitForkNode, "initialization.0.source_ref", "refs/heads/"+branchName),
					// the limited fork has no other branch to be the default
					resource.TestCheckResourceAttr(gitForkNode, "default_branch", "refs/heads/"+branchName),
					// the fork limited to the second branch holds that branch and not the default one
					checkGitForkBranches(gitForkNode, []string{branchName}, []string{"master"}),
					// a fork without source_ref holds the default branch
					checkGitForkBranches("betterado_git_repository.full", []string{"master"}, nil),
				),
			},
			{
				Config:             hclGitRepositoryForkSourceRef(parentName, forkName, fullForkName, branchName),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// checkGitForkBranches asserts which branches the fork holds.
func checkGitForkBranches(node string, want, unwanted []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		clients, err := getDirectClient()
		if err != nil {
			return err
		}
		refs, err := clients.GitReposClient.GetRefs(context.Background(), git.GetRefsArgs{
			RepositoryId: converter.String(rs.Primary.ID),
			Filter:       converter.String("heads/"),
		})
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, ref := range refs.Value {
			have[strings.TrimPrefix(converter.ToString(ref.Name, ""), "refs/heads/")] = true
		}
		for _, b := range want {
			if !have[b] {
				return fmt.Errorf("the fork has no branch %q (it has %v)", b, have)
			}
		}
		for _, b := range unwanted {
			if have[b] {
				return fmt.Errorf("the fork has branch %q, source_ref should have limited it (it has %v)", b, have)
			}
		}
		return nil
	}
}

func TestAccGitRepository_importSourceOverwrite(t *testing.T) {
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryImportOptions(name, `source_overwrite = false`),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(name),
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.source_overwrite", "false"),
					resource.TestCheckResourceAttrSet(gitRepoNode, "default_branch"),
				),
			},
			{
				Config:             hclGitRepositoryImportOptions(name, `source_overwrite = false`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepository_importDeleteServiceEndpoint(t *testing.T) {
	name := testutils.GenerateResourceName()
	nextName := testutils.GenerateResourceName()
	endpointName := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclGitRepositoryImportEndpoint(name, endpointName, true),
				Check: resource.ComposeTestCheckFunc(
					checkGitRepoExists(name),
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.delete_service_endpoint_after_import", "true"),
					resource.TestCheckResourceAttrSet(gitRepoNode, "default_branch"),
					checkEndpointDeletedByImport("betterado_serviceendpoint_generic_git.test"),
				),
				// the service removes the connection once the import is done
				ExpectNonEmptyPlan: true,
			},
			{
				// The connection no longer exists, so it is dropped from the configuration without
				// being destroyed (the service already did): destroying it would fail.
				Config: hclGitRepositoryAfterEndpointRemoved(nextName, endpointRemovedAddress),
				Check:  resource.TestCheckResourceAttr(gitRepoNode, "name", nextName),
			},
		},
	})
}

// checkEndpointDeletedByImport asserts the service connection used by the import is gone.
func checkEndpointDeletedByImport(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		return testutils.EventuallyGone(func() error {
			return serviceEndpointStillServed(rs.Primary.Attributes["project_id"], rs.Primary.ID)
		})
	}
}

// serviceEndpointStillServed returns an error while the service connection still exists.
func serviceEndpointStillServed(projectID, endpointID string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building direct client: %w", err)
	}
	id, err := uuid.Parse(endpointID)
	if err != nil {
		return fmt.Errorf("parsing service connection id %q: %w", endpointID, err)
	}
	endpoint, err := clients.ServiceEndpointClient.GetServiceEndpointDetails(context.Background(), serviceendpoint.GetServiceEndpointDetailsArgs{
		Project:    converter.String(projectID),
		EndpointId: &id,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return fmt.Errorf("looking up service connection %s: %w", endpointID, err)
	}
	if endpoint != nil && endpoint.Id != nil {
		return fmt.Errorf("service connection %s still exists", endpointID)
	}
	return nil
}

func TestAccGitRepository_tfvcImport(t *testing.T) {
	project := os.Getenv("AZDO_TEST_TFVC_PROJECT_NAME")
	tfvcPath := os.Getenv("AZDO_TEST_TFVC_PATH")
	if project == "" || tfvcPath == "" {
		t.Skip("Skipping as AZDO_TEST_TFVC_PROJECT_NAME or AZDO_TEST_TFVC_PATH is not set: a project with TFVC source control is needed")
	}
	name := testutils.GenerateResourceName()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkGitRepoDestroyed,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type                            = "Import"
    source_type                          = "Tfvc"
    tfvc_path                            = %[3]q
    tfvc_import_history                  = true
    tfvc_import_history_duration_in_days = 30
  }
}
`, project, name, tfvcPath),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.source_type", "Tfvc"),
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.tfvc_path", tfvcPath),
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.tfvc_import_history", "true"),
					resource.TestCheckResourceAttr(gitRepoNode, "initialization.0.tfvc_import_history_duration_in_days", "30"),
					resource.TestCheckResourceAttrSet(gitRepoNode, "default_branch"),
				),
			},
			{
				Config: fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type                            = "Import"
    source_type                          = "Tfvc"
    tfvc_path                            = %[3]q
    tfvc_import_history                  = true
    tfvc_import_history_duration_in_days = 30
  }
}
`, project, name, tfvcPath),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccGitRepository_planTimeValidation(t *testing.T) {
	name := testutils.GenerateResourceName()
	block := func(extra, init string) string {
		return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  %[2]s
  initialization {
    %[3]s
  }
}
`, SharedFixtureProjectName, extra, init)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheckGitRepository(t) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      block(`name = "   "`, `init_type = "Clean"`),
				ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+empty\s+or\s+start\s+or\s+end\s+with\s+whitespace`),
			},
			{
				Config:      block(fmt.Sprintf("name = %q\n  default_branch = \"main\"", name), `init_type = "Clean"`),
				ExpectError: regexp.MustCompile(`(?s)fully\s+qualified\s+branch\s+ref`),
			},
			{
				Config: block(fmt.Sprintf("name = %q", name), `init_type = "Import"
    source_type = "Git"
    source_url = "`+gitPublicRepo+`"
    service_connection_id = "not-a-uuid"`),
				ExpectError: regexp.MustCompile(`"not-a-uuid"\s+given\s+for\s+"initialization\[0\]\.service_connection_id"\s+is\s+not\s+a\s+UUID`),
			},
			{
				Config: block(fmt.Sprintf("name = %q", name), `init_type = "Clean"
    source_ref = "refs/heads/main"`),
				ExpectError: regexp.MustCompile(`(?s)requires\s+"init_type"\s+to\s+be\s+"Fork"`),
			},
		},
	})
}

// hclGitRepositoryFork creates a parent, a second repository and a fork of the one named by parent.
func hclGitRepositoryFork(parentName, forkName, otherName, parent string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository" "other" {
  project_id = data.betterado_project.test.id
  name       = %[4]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository" "fork" {
  project_id           = data.betterado_project.test.id
  parent_repository_id = betterado_git_repository.%[5]s.id
  name                 = %[3]q
  initialization {
    init_type = "Fork"
  }
}
`, SharedFixtureProjectName, parentName, forkName, otherName, parent)
}

// hclGitRepositoryForkSourceRef forks a parent that holds two branches: once limited to the second branch, once without source_ref.
func hclGitRepositoryForkSourceRef(parentName, forkName, fullForkName, branchName string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}

resource "betterado_git_repository_branch" "dev" {
  repository_id = betterado_git_repository.test.id
  name          = %[4]q
  ref_branch    = "master"
}

resource "betterado_git_repository" "fork" {
  project_id           = data.betterado_project.test.id
  parent_repository_id = betterado_git_repository.test.id
  name                 = %[3]q
  initialization {
    init_type  = "Fork"
    source_ref = "refs/heads/%[4]s"
  }
  depends_on = [betterado_git_repository_branch.dev]
}

resource "betterado_git_repository" "full" {
  project_id           = data.betterado_project.test.id
  parent_repository_id = betterado_git_repository.test.id
  name                 = %[5]q
  initialization {
    init_type = "Fork"
  }
  depends_on = [betterado_git_repository_branch.dev]
}
`, SharedFixtureProjectName, parentName, forkName, branchName, fullForkName)
}

// hclGitRepositoryImportOptions imports the public repository with extra initialization settings.
func hclGitRepositoryImportOptions(repoName, extra string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type   = "Import"
    source_type = "Git"
    source_url  = %[3]q
    %[4]s
  }
}
`, SharedFixtureProjectName, repoName, gitPublicRepo, extra)
}

// hclGitRepositoryImportEndpoint imports the public repository through a service connection.
func hclGitRepositoryImportEndpoint(repoName, endpointName string, deleteAfter bool) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

resource "betterado_serviceendpoint_generic_git" "test" {
  project_id            = data.betterado_project.test.id
  service_endpoint_name = %[3]q
  repository_url        = %[4]q
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type                            = "Import"
    source_type                          = "Git"
    source_url                           = %[4]q
    service_connection_id                = betterado_serviceendpoint_generic_git.test.id
    delete_service_endpoint_after_import = %[5]t
  }
}
`, SharedFixtureProjectName, repoName, endpointName, gitPublicRepo, deleteAfter)
}

// hclGitRepositoryAfterEndpointRemoved holds a clean repository and forgets a service connection
// the service has already deleted.
func hclGitRepositoryAfterEndpointRemoved(repoName, endpointAddress string) string {
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}

removed {
  from = %[3]s
  lifecycle {
    destroy = false
  }
}

resource "betterado_git_repository" "test" {
  project_id = data.betterado_project.test.id
  name       = %[2]q
  initialization {
    init_type = "Clean"
  }
}
`, SharedFixtureProjectName, repoName, endpointAddress)
}
