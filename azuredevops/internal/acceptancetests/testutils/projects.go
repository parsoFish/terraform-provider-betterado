package testutils

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// getProjectClient returns an AggregatedClient suitable for project lookups.
// When the SDKv2 provider singleton has not been configured (e.g. tests using
// ProtoV6ProviderFactories / GetProviderFactories), Meta() is nil; in
// that case we build a fresh client directly from the environment.
func getProjectClient() (*client.AggregatedClient, error) {
	if meta := GetProvider().Meta(); meta != nil {
		return meta.(*client.AggregatedClient), nil
	}
	return GetDirectClient()
}

// CheckProjectExists Given the name of an AzDO project, this will return a function that will check whether
// or not the project (1) exists in the state and (2) exist in AzDO and (3) has the correct name
func CheckProjectExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		resource, ok := s.RootModule().Resources["betterado_project.project"]
		if !ok {
			return fmt.Errorf("Did not find a project in the TF state")
		}

		clients, err := getProjectClient()
		if err != nil {
			return fmt.Errorf("getProjectClient: %v", err)
		}
		id := resource.Primary.ID
		project, err := readProject(clients, id)
		if err != nil {
			return fmt.Errorf("Project with ID=%s cannot be found!. Error=%v", id, err)
		}

		if *project.Name != expectedName {
			return fmt.Errorf("Project with ID=%s has Name=%s, but expected Name=%s", id, *project.Name, expectedName)
		}

		return nil
	}
}

// CheckProjectDestroyed verifies that all projects referenced in the state are destroyed. This will be invoked
// *after* terraform destroys the resource but *before* the state is wiped clean. The service keeps answering for
// a soft-deleted project for a while, so each lookup is retried (EventuallyGone) before it counts as a failure.
func CheckProjectDestroyed(s *terraform.State) error {
	clients, err := getProjectClient()
	if err != nil {
		return fmt.Errorf("getProjectClient: %v", err)
	}
	read := projectLookupForDestroy(ProjectPoolEnabled(), func(id string) (*core.TeamProject, error) { return readProject(clients, id) })
	return checkProjectsGone(s, read, goneTimeout, goneInterval)
}

// projectLookupForDestroy turns a project lookup into the answer a destroy check wants:
// an error once the project is gone. With the project pool on, destroying a project
// releases it to the standing range instead of deleting it, so a project that still
// exists under a standing name counts as destroyed. A project that still carries its
// own name does not.
func projectLookupForDestroy(poolOn bool, lookup func(id string) (*core.TeamProject, error)) func(id string) error {
	return func(id string) error {
		project, err := lookup(id)
		if err != nil {
			return err
		}
		if poolOn && project != nil && project.Name != nil && IsStandingProjectName(*project.Name) {
			return fmt.Errorf("project %s was released to the standing range of the project pool", id)
		}
		return nil
	}
}

// ProjectReleasedToPool reports whether the project with this id exists under a standing
// name of the project pool: with the pool on, that is what destroying a project leaves.
// It is false when the pool is off, when the project is gone and when it cannot be read.
func ProjectReleasedToPool(id string) bool {
	if !ProjectPoolEnabled() {
		return false
	}
	clients, err := getProjectClient()
	if err != nil {
		return false
	}
	project, err := readProject(clients, id)
	return err == nil && project != nil && project.Name != nil && IsStandingProjectName(*project.Name)
}

// checkProjectsGone verifies that read fails (the project does not exist) for every project in the state.
func checkProjectsGone(s *terraform.State, read func(id string) error, timeout, interval time.Duration) error {
	// verify that every project referenced in the state does not exist in AzDO
	for _, resource := range s.RootModule().Resources {
		if resource.Type != "betterado_project" {
			continue
		}

		id := resource.Primary.ID
		err := eventuallyGone(timeout, interval, func() error {
			// indicates the project still exists - this should fail the test
			if err := read(id); err == nil {
				return fmt.Errorf("project with ID %s should not exist", id)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func readProject(clients *client.AggregatedClient, identifier string) (*core.TeamProject, error) {
	return clients.CoreClient.GetProject(clients.Ctx, core.GetProjectArgs{
		ProjectId:           &identifier,
		IncludeCapabilities: converter.Bool(true),
		IncludeHistory:      converter.Bool(false),
	})
}
