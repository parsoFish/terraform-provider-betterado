package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azdoapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// checkReleaseDefinitionHasGates verifies that the persisted release definition
// has at least one gate in the pre-deployment gates of the first environment.
func checkReleaseDefinitionHasGates() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := getReleaseDefinitionFromState(s)
		if err != nil {
			return err
		}
		if def.Environments == nil || len(*def.Environments) == 0 {
			return fmt.Errorf("expected at least one environment")
		}
		env := (*def.Environments)[0]
		if env.PreDeploymentGates == nil {
			return fmt.Errorf("expected pre_deployment_gates on first environment to be set")
		}
		if env.PreDeploymentGates.Gates == nil || len(*env.PreDeploymentGates.Gates) == 0 {
			return fmt.Errorf("expected at least one gate in pre_deployment_gates; got 0")
		}
		return nil
	}
}

// checkReleaseDefinitionQueueSet verifies that the first agent-based deploy phase
// has a non-zero queueId in the API response.
func checkReleaseDefinitionQueueSet() resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := getReleaseDefinitionFromState(s)
		if err != nil {
			return err
		}
		if def.Environments == nil || len(*def.Environments) == 0 {
			return fmt.Errorf("expected at least one environment")
		}
		env := (*def.Environments)[0]
		if env.DeployPhases == nil || len(*env.DeployPhases) == 0 {
			return fmt.Errorf("expected at least one deploy phase")
		}
		// DeployPhases are raw interface{} from JSON; extract queueId from first phase's deploymentInput
		firstPhase, ok := (*env.DeployPhases)[0].(map[string]interface{})
		if !ok {
			return fmt.Errorf("unexpected deploy phase type")
		}
		di, ok := firstPhase["deploymentInput"].(map[string]interface{})
		if !ok {
			return fmt.Errorf("deploymentInput not found in first phase")
		}
		queueID, ok := di["queueId"]
		if !ok {
			return fmt.Errorf("queueId not set in deploymentInput; expected a non-zero queue")
		}
		switch v := queueID.(type) {
		case float64:
			if v == 0 {
				return fmt.Errorf("queueId is 0; expected a real queue ID")
			}
		case int:
			if v == 0 {
				return fmt.Errorf("queueId is 0; expected a real queue ID")
			}
		}
		return nil
	}
}

// checkReleaseDefinitionAgentSpecification verifies that agentSpecification.identifier
// persisted in the ADO API response for the first deploy phase of the first environment.
// This is the API-level verification for AC2/WI-9.
func checkReleaseDefinitionAgentSpecification(expectedIdentifier string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := getReleaseDefinitionFromState(s)
		if err != nil {
			return err
		}
		if def.Environments == nil || len(*def.Environments) == 0 {
			return fmt.Errorf("expected at least one environment")
		}
		env := (*def.Environments)[0]
		if env.DeployPhases == nil || len(*env.DeployPhases) == 0 {
			return fmt.Errorf("expected at least one deploy phase")
		}
		firstPhase, ok := (*env.DeployPhases)[0].(map[string]interface{})
		if !ok {
			return fmt.Errorf("unexpected deploy phase type")
		}
		di, ok := firstPhase["deploymentInput"].(map[string]interface{})
		if !ok {
			return fmt.Errorf("deploymentInput not found in first phase")
		}
		agentSpec, ok := di["agentSpecification"].(map[string]interface{})
		if !ok {
			return fmt.Errorf("agentSpecification not found in deploymentInput; expected identifier %q", expectedIdentifier)
		}
		identifier, ok := agentSpec["identifier"].(string)
		if !ok || identifier == "" {
			return fmt.Errorf("agentSpecification.identifier is empty; expected %q", expectedIdentifier)
		}
		if identifier != expectedIdentifier {
			return fmt.Errorf("agentSpecification.identifier = %q; want %q", identifier, expectedIdentifier)
		}
		return nil
	}
}

// --- Check functions ---

// captureReleaseEvidence performs a real live API GET of the created release
// definition and persists the response as forge demo live-evidence (before the
// resource is destroyed). Modeled on captureTaskGroupEvidence; uses the release
// client + the vsrm host. Best-effort: a capture failure never fails the test —
// the read-back assertions are the authoritative live proof; this only feeds the
// demo (forge demo render back-fills .forge/live-evidence/<label>.json into
// demo.json, joined on the matching checkpoint label).
func captureReleaseEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		def, err := getReleaseDefinitionFromResource(res)
		if err != nil {
			return nil //nolint:nilerr // best-effort demo evidence; the read-back assertions are the authoritative live proof
		}
		if def == nil || def.Id == nil {
			return nil
		}
		projectID := res.Primary.Attributes["project_id"]
		// The Release API lives on the vsrm host, not dev.azure.com.
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		vsrmURL := strings.Replace(orgURL, "https://dev.azure.com", "https://vsrm.dev.azure.com", 1)
		url := fmt.Sprintf("%s/%s/_apis/release/definitions/%d?api-version=7.1", vsrmURL, projectID, *def.Id)
		if err := testutils.CaptureLiveEvidence("acceptance-resource", url, def); err != nil {
			return nil //nolint:nilerr // best-effort demo evidence; never fail the test on a capture miss
		}
		return nil
	}
}

func checkReleaseDefinitionExists(expectedName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		def, err := getReleaseDefinitionFromState(s)
		if err != nil {
			return err
		}
		if def.Name == nil || *def.Name != expectedName {
			return fmt.Errorf("expected release definition name %q but got %v", expectedName, def.Name)
		}
		return nil
	}
}

func checkReleaseDefinitionDestroyed(s *terraform.State) error {
	for _, resource := range s.RootModule().Resources {
		if resource.Type != "betterado_release_definition" {
			continue
		}
		if _, err := getReleaseDefinitionFromResource(resource); err == nil {
			return fmt.Errorf("unexpectedly found release definition that should be deleted")
		}
	}
	return nil
}

func getReleaseDefinitionFromState(s *terraform.State) (*release.ReleaseDefinition, error) {
	for _, res := range s.RootModule().Resources {
		if res.Type == "betterado_release_definition" {
			return getReleaseDefinitionFromResource(res)
		}
	}
	return nil, fmt.Errorf("no betterado_release_definition found in state")
}

func getReleaseDefinitionFromResource(res *terraform.ResourceState) (*release.ReleaseDefinition, error) {
	defID, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	// Build a fresh API client from env vars: the provider the test harness starts
	// runs in another process.
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	if orgURL == "" || pat == "" {
		// Fall back to the legacy path so non-mux tests still work.
		clients := testutils.GetCheckClient()
		return clients.ReleaseClient.GetReleaseDefinition(context.Background(), release.GetReleaseDefinitionArgs{
			Project:      &projectID,
			DefinitionId: &defID,
		})
	}
	authProvider := azdoapi.NewAuthProviderPAT(pat)
	clients, err := client.GetAzdoClient(context.Background(), authProvider, orgURL)
	if err != nil {
		return nil, fmt.Errorf("getReleaseDefinitionFromResource: GetAzdoClient: %w", err)
	}
	return clients.ReleaseClient.GetReleaseDefinition(context.Background(), release.GetReleaseDefinitionArgs{
		Project:      &projectID,
		DefinitionId: &defID,
	})
}
