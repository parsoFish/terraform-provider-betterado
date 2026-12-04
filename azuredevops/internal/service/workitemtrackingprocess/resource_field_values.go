package workitemtrackingprocess

// resource_field_values.go — write settling for
// betterado_workitemtrackingprocess_field.

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
)

// fieldMinPollInterval is the wait between reads while the service catches up
// with a write. Set to 0 in tests.
var fieldMinPollInterval = time.Second

// fieldSettleTimeout bounds how long a write waits to become visible.
const fieldSettleTimeout = 2 * time.Minute

// fieldWrite is what Create or Update asked the service to store.
type fieldWrite struct {
	readOnly bool
	required bool
}

// fieldReflectsWrite reports whether a field read carries what was written.
// The service omits false booleans.
func fieldReflectsWrite(field *workitemtrackingprocess.ProcessWorkItemTypeField, want fieldWrite) bool {
	if field == nil || field.Name == nil {
		return false
	}
	if (field.ReadOnly != nil && *field.ReadOnly) != want.readOnly {
		return false
	}
	return (field.Required != nil && *field.Required) == want.required
}

// settleField returns the field as the service now holds it. The write
// response is used when it already reflects the write; otherwise the field is
// read until it does (the service is eventually consistent), bounded by
// fieldSettleTimeout.
func (r *fieldResource) settleField(ctx context.Context, written *workitemtrackingprocess.ProcessWorkItemTypeField, args workitemtrackingprocess.GetWorkItemTypeFieldArgs, want fieldWrite) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
	if fieldReflectsWrite(written, want) {
		return written, nil
	}
	raw, err := pollUntilConsistent(ctx, fieldSettleTimeout, fieldMinPollInterval, 1, func() (interface{}, string, error) {
		got, err := r.client.WorkItemTrackingProcessClient.GetWorkItemTypeField(ctx, args)
		if err != nil {
			return nil, "", err
		}
		if fieldReflectsWrite(got, want) {
			return got, "consistent", nil
		}
		return got, "inconsistent", nil
	})
	if err != nil {
		return nil, fmt.Errorf("waiting for the written field to become readable: %w", err)
	}
	return raw.(*workitemtrackingprocess.ProcessWorkItemTypeField), nil
}
