//go:build all || resource_serviceendpoint_azurerm || resource_serviceendpoint_kubernetes

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// Helpers for the tests that prove a service endpoint whose creation the
// service rejects (backlog item serviceendpoint-api-022): the apply must fail
// with the service's own message, and nothing may be left behind.

// svcEpFailedOperationRegexp matches the error the provider returns when the
// service reports a failed operation status: the "not ready" summary, then
// "the operation failed: <the service's message>". Terraform wraps long
// diagnostics, so the words of the message are separated by any run of
// whitespace and the box-drawing character of a wrapped line.
func svcEpFailedOperationRegexp(serviceMessage string) *regexp.Regexp {
	words := strings.Fields(serviceMessage)
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = regexp.QuoteMeta(w)
	}
	const sep = `[\s│]+`
	return regexp.MustCompile(`(?s)Service` + sep + `endpoint` + sep + `is` + sep + `not` + sep + `ready` +
		`.*the` + sep + `operation` + sep + `failed:` + sep + strings.Join(quoted, sep))
}

// svcEpListedByName lists the service endpoints of the shared fixture project,
// failed ones included, and returns the id of the one with the name ("" when
// there is none).
func svcEpListedByName(name string) (string, error) {
	clients, err := getDirectClient()
	if err != nil {
		return "", fmt.Errorf("build client: %w", err)
	}
	project := SharedFixtureProjectName
	includeFailed := true
	eps, err := clients.ServiceEndpointClient.GetServiceEndpoints(context.Background(),
		serviceendpoint.GetServiceEndpointsArgs{Project: &project, IncludeFailed: &includeFailed})
	if err != nil {
		return "", fmt.Errorf("listing the service endpoints of %s: %w", project, err)
	}
	if eps == nil {
		return "", nil
	}
	for _, ep := range *eps {
		if ep.Name != nil && *ep.Name == name {
			return fmt.Sprint(ep.Id), nil
		}
	}
	return "", nil
}

// requireSvcEpListedAfterFailure is a step's PreConfig: it fails the test
// unless the endpoint the failed apply stored is listed in the project. It
// proves the lookup in checkSvcEpNamedGoneEventually can see a failed endpoint,
// so its later "gone" means gone and not "invisible".
func requireSvcEpListedAfterFailure(t *testing.T, name string) func() {
	return func() {
		t.Helper()
		id, err := svcEpListedByName(name)
		if err != nil {
			t.Fatalf("the failed apply must have left the endpoint %q tracked: %v", name, err)
		}
		if id == "" {
			t.Fatalf("the failed apply left no service endpoint %q in the project: the provider did not store it, or the list hides failed endpoints", name)
		}
	}
}

// checkSvcEpNamedGoneEventually proves no service endpoint with the name is
// left in the shared fixture project, failed ones included. It looks the name
// up in the project instead of walking the state: after a failed create the
// resource is tainted and the test harness destroys it before CheckDestroy
// runs, so the state it receives is empty and a check of the state proves
// nothing.
func checkSvcEpNamedGoneEventually(name string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		return testutils.EventuallyGone(func() error {
			id, err := svcEpListedByName(name)
			if err != nil {
				return err
			}
			if id != "" {
				return fmt.Errorf("service endpoint %q (%s) is still in project %s after destroy", name, id, SharedFixtureProjectName)
			}
			return nil
		})
	}
}
