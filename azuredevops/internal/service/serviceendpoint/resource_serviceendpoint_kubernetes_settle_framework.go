package serviceendpoint

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	seKubernetesOperationInProgress = "InProgress"
	seKubernetesOperationFailed     = "Failed"
)

// The service verifies a new Kubernetes endpoint in the background and, when
// that operation ends, writes the record it started from back over the
// endpoint. An update applied while the operation is still running is then
// overwritten: the endpoint reads back with its create-time name and
// description. Create therefore waits for the operation to end. These are
// variables so a unit test can shorten them.
var (
	seKubernetesOperationPollInterval time.Duration // zero: the retry package's default
	seKubernetesOperationTimeout      = 2 * time.Minute
)

// seKubernetesOperationOutcome reads the state and message out of the
// operationStatus object the service returns on an endpoint. A missing or
// unrecognised value has no state: there is no operation to wait for.
func seKubernetesOperationOutcome(op interface{}) (state, message string) {
	m, ok := op.(map[string]interface{})
	if !ok {
		return "", ""
	}
	state, _ = m["state"].(string)
	message, _ = m["statusMessage"].(string)
	return state, message
}

// seKubernetesAwaitOperation polls the endpoint until its background
// operation is no longer in progress, bounded by seKubernetesOperationTimeout
// and by ctx. It returns the final state and status message; the error is
// non-nil when a read fails, the context ends or the timeout is reached.
func seKubernetesAwaitOperation(ctx context.Context, c serviceendpoint.Client, endpointID uuid.UUID, projectID string, op interface{}) (state, message string, err error) {
	state, message = seKubernetesOperationOutcome(op)
	if state != seKubernetesOperationInProgress {
		return state, message, nil
	}

	// The first read waits: the write's answer says the operation is in progress.
	err = retry.Until(ctx, retry.Options{
		What:     "the service endpoint operation to finish",
		Timeout:  seKubernetesOperationTimeout, // the operation runs in the background of the service
		Delay:    seKubernetesOperationPollInterval,
		Interval: seKubernetesOperationPollInterval,
	}, func(ctx context.Context) (bool, error) {
		ep, getErr := c.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &endpointID,
			Project:    &projectID,
		})
		if getErr != nil {
			return false, getErr
		}
		if ep == nil {
			return false, fmt.Errorf("the service endpoint %s was not returned while waiting for its operation", endpointID)
		}
		state, message = seKubernetesOperationOutcome(ep.OperationStatus)
		return state != seKubernetesOperationInProgress, nil
	})
	if err != nil {
		return state, message, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("the service endpoint operation was still in progress after %s", t.Timeout)
		})
	}
	return state, message, nil
}
