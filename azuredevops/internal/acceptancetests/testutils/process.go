package testutils

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// CheckProcessDestroyed verifies that all processes referenced in the state are destroyed. This will be invoked
// *after* terraform destroys the resource but *before* the state is wiped clean.
//
// Note: builds the client directly from environment variables, so it needs no PreCheck.
func CheckProcessDestroyed(s *terraform.State) error {
	// Load secrets.env so credentials are available when running under forge.
	loadSecretsEnv()

	orgURL := os.Getenv("AZDO_ORG_SERVICE_URL")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	authProvider := azuredevops.NewAuthProviderPAT(pat)
	clients, err := client.GetAzdoClient(context.Background(), authProvider, orgURL)
	if err != nil {
		return fmt.Errorf("CheckProcessDestroyed: building client: %w", err)
	}

	timeout := 10 * time.Second

	// verify that every process referenced in the state does not exist in AzDO
	for _, resource := range s.RootModule().Resources {
		if resource.Type != "betterado_workitemtrackingprocess_process" {
			continue
		}

		id, err := uuid.Parse(resource.Primary.ID)
		if err != nil {
			return err
		}

		err = retry.Retry(context.Background(), retry.Options{
			What:      fmt.Sprintf("process %s to be gone", id),
			Timeout:   timeout,
			Retryable: func(err error) bool { return errors.Is(err, errProcessStillExists) },
		}, func(context.Context) error {
			_, err := readProcess(clients, id)
			if err == nil {
				return fmt.Errorf("process with ID %s should not exist: %w", id.String(), errProcessStillExists)
			}
			if utils.ResponseWasNotFound(err) {
				return nil
			}
			return err
		})
		var timedOut *retry.TimeoutError
		if errors.As(err, &timedOut) && timedOut.LastError != nil {
			err = timedOut.LastError
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// errProcessStillExists marks a read that still finds the process, which is worth another try.
var errProcessStillExists = errors.New("the process is still served")

func readProcess(clients *client.AggregatedClient, identifier uuid.UUID) (*core.Process, error) {
	return clients.CoreClient.GetProcessById(context.Background(), core.GetProcessByIdArgs{
		ProcessId: &identifier,
	})
}

func GenerateWorkItemTypeName() string {
	return strings.ReplaceAll(GenerateResourceName(), "-", "")
}
