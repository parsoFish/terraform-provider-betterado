package serviceendpoint

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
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
	seKubernetesOperationPollInterval = time.Second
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

	deadline := time.NewTimer(seKubernetesOperationTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(seKubernetesOperationPollInterval)
	defer ticker.Stop()

	for state == seKubernetesOperationInProgress {
		select {
		case <-ctx.Done():
			return state, message, ctx.Err()
		case <-deadline.C:
			return state, message, fmt.Errorf("the service endpoint operation was still in progress after %s", seKubernetesOperationTimeout)
		case <-ticker.C:
		}

		ep, getErr := c.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &endpointID,
			Project:    &projectID,
		})
		if getErr != nil {
			return state, message, getErr
		}
		if ep == nil {
			return state, message, fmt.Errorf("the service endpoint %s was not returned while waiting for its operation", endpointID)
		}
		state, message = seKubernetesOperationOutcome(ep.OperationStatus)
	}
	return state, message, nil
}
