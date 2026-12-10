package workitemtrackingprocess

// resource_field_values.go — write settling for
// betterado_workitemtrackingprocess_field.

import (
	"context"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// fieldMinPollInterval is the wait between reads while the service catches up
// with a write. Set to 0 in tests.
var fieldMinPollInterval time.Duration // zero: the retry package's default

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
// read until it does (the service is eventually consistent).
func (r *fieldResource) settleField(ctx context.Context, written *workitemtrackingprocess.ProcessWorkItemTypeField, args workitemtrackingprocess.GetWorkItemTypeFieldArgs, want fieldWrite) (*workitemtrackingprocess.ProcessWorkItemTypeField, error) {
	if fieldReflectsWrite(written, want) {
		return written, nil
	}
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     "the written field to become readable",
		Timeout:  fieldSettleTimeout,
		Interval: fieldMinPollInterval,
	}, func(ctx context.Context) (*workitemtrackingprocess.ProcessWorkItemTypeField, bool, error) {
		got, err := r.client.WorkItemTrackingProcessClient.GetWorkItemTypeField(ctx, args)
		if err != nil {
			return nil, false, err
		}
		return got, fieldReflectsWrite(got, want), nil
	})
	if err != nil {
		return nil, retry.Wrapf(err, "waiting for the written field to become readable")
	}
	return got, nil
}

// fieldSettleTimeout bounds how long a write waits to become visible.
const fieldSettleTimeout = 2 * time.Minute
