//go:build all || data_check_configuration || resource_check_securefile

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// checkConfigAccCheckDestroyed asserts, with a retry for the service's eventual
// consistency, that no check of the given resource types is left.
func checkConfigAccCheckDestroyed(resourceTypes ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			for _, rt := range resourceTypes {
				if err := testutils.CheckPipelineCheckDestroyed(rt)(s); err != nil {
					return err
				}
			}
			return nil
		})
	}
}

// checkConfigAccEvidence captures the live response of one check, once per test. Capturing
// evidence is best effort and never fails an assertion.
func checkConfigAccEvidence(label, resNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[resNode]
		if !ok {
			return nil
		}
		clients, clientErr := testutils.GetADOClientsFromEnv()
		id, idErr := strconv.Atoi(res.Primary.ID)
		if clientErr != nil || idErr != nil {
			return nil //nolint:nilerr // best effort: evidence must never fail an assertion
		}
		projectID := res.Primary.Attributes["project_id"]
		check, err := clients.PipelinesChecksClientExtras.GetCheckConfiguration(context.Background(), pipelineschecksextras.GetCheckConfigurationArgs{
			Project: &projectID, Id: &id,
			Expand: converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
		})
		if err != nil || check == nil {
			return nil //nolint:nilerr // best effort: evidence must never fail an assertion
		}
		url := fmt.Sprintf("%s/%s/_apis/pipelines/checks/configurations/%d?$expand=settings", strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), projectID, id)
		_ = testutils.CaptureLiveEvidence(label, url, check)
		return nil
	}
}
