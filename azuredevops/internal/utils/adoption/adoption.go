// Package adoption is the one place that implements rule 6 of AGENTS.md for
// the resources over a setting the service always has (there is no create or
// delete route; Create writes over an existing value and Delete cannot remove
// the object).
//
// Create reads the live value first and records it in the resource's private
// state (Record), writes, and saves state (Keep) before any step that can
// still fail, so a failed settle or read-back never loses the record. Delete
// puts the recorded value back and reads it back to confirm (Restore). A
// resource that was imported has no record: Delete leaves the value as it is.
package adoption

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// maxShownLen cuts a value shown in an error message.
	maxShownLen = 600
)

// Store is the part of the framework's private state this package uses. A
// request's and a response's Private both satisfy it.
type Store interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// Record saves the value the setting held before Terraform first wrote it.
func Record[T any](ctx context.Context, store Store, key string, prior T) diag.Diagnostics {
	var diags diag.Diagnostics
	raw, err := json.Marshal(prior)
	if err != nil {
		diags.AddError("Recording the existing value", fmt.Sprintf("encoding the value the setting holds now: %s", err))
		return diags
	}
	diags.Append(store.SetKey(ctx, key, raw)...)
	return diags
}

// Recorded loads the value saved by Record. found is false when nothing was
// recorded (an imported resource, or a resource created by an earlier
// version), which is not an error. A record that cannot be decoded is.
func Recorded[T any](ctx context.Context, store Store, key string) (value T, found bool, diags diag.Diagnostics) {
	raw, d := store.GetKey(ctx, key)
	diags.Append(d...)
	if diags.HasError() || len(raw) == 0 {
		return value, false, diags
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		var zero T
		diags.AddError("Reading the recorded value", fmt.Sprintf("the value recorded when the setting was adopted cannot be decoded: %s", err))
		return zero, false, diags
	}
	return value, true, diags
}

// Keep saves model as the resource's state, with every unknown value as null,
// so that Terraform tracks the resource (as tainted) and its private record
// survives when a later step of Create returns an error. Call it as soon as
// the write has been accepted, before settling or reading back.
func Keep(ctx context.Context, state *tfsdk.State, model any) diag.Diagnostics {
	diags := state.Set(ctx, model)
	if diags.HasError() {
		return diags
	}
	known, err := tftypes.Transform(state.Raw, func(_ *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if !v.IsKnown() {
			return tftypes.NewValue(v.Type(), nil), nil
		}
		return v, nil
	})
	if err != nil {
		diags.AddError("Saving the state", fmt.Sprintf("removing unknown values from the state kept for a failed apply: %s", err))
		return diags
	}
	state.Raw = known
	return diags
}

// Plan says how to restore one kind of setting.
type Plan[T any] struct {
	// What names the setting in messages, for example "settings of team <id>".
	What string
	// Key is the private-state key Record used.
	Key string
	// Put writes the recorded value back.
	Put func(ctx context.Context, want T) error
	// Get reads the live value.
	Get func(ctx context.Context) (T, error)
	// Matches reports whether got shows want. It compares what the service
	// keeps, not what the write sent (the service may normalise).
	Matches func(want, got T) bool
	// Gone reports whether err means the setting's parent no longer exists, in
	// which case there is nothing to restore.
	Gone func(err error) bool
	// Timeout and Interval bound the read-back; zero values use the defaults.
	Timeout, Interval time.Duration
}

// Restore puts the recorded value back and reads it back to confirm. Without
// a record (an imported resource) it leaves the value as it is. A value the
// service refuses, or does not show after the restore, is an error that names
// the setting and shows both values; nothing falls back to defaults.
func Restore[T any](ctx context.Context, store Store, p Plan[T]) diag.Diagnostics {
	want, found, diags := Recorded[T](ctx, store, p.Key)
	if diags.HasError() {
		return diags
	}
	if !found {
		log.Printf("[DEBUG] adoption: no value was recorded for the %s (imported), leaving it as it is", p.What)
		diags.Append(NoRecord(p.What)...)
		return diags
	}
	title := "Restoring the " + p.What

	if err := p.Put(ctx, want); err != nil {
		if p.isGone(err) {
			return diags
		}
		diags.AddError(title, fmt.Sprintf("the service refused the value recorded when the setting was adopted (%s): %s", shown(want), err))
		return diags
	}

	var got T
	err := retry.UntilDiff(ctx, retry.Options{
		What:     "the recorded value " + shown(want) + " to be confirmed",
		Timeout:  p.Timeout,
		Interval: p.Interval,
	}, func(context.Context) (string, error) {
		// The read runs on the caller's context, whose values (and cancellation) the wait keeps.
		read, err := p.Get(ctx)
		if err != nil {
			return "", err
		}
		got = read
		if p.Matches(want, read) {
			return "", nil
		}
		return shown(read), nil
	})
	switch {
	case err == nil:
	case retry.IsTimeout(err) && !errors.Is(err, context.DeadlineExceeded):
		diags.AddError(title, fmt.Sprintf("the recorded value %s could not be put back: the service still shows %s after %s", shown(want), shown(got), timeoutOf(err)))
	case ctx.Err() != nil:
		diags.AddError(title, fmt.Sprintf("stopped while confirming the recorded value %s: %s", shown(want), ctx.Err()))
	case p.isGone(err):
	default:
		diags.AddError(title, fmt.Sprintf("reading the %s back after putting the recorded value (%s) back: %s", p.What, shown(want), err))
	}
	return diags
}

// timeoutOf is the timeout a wait ran out of.
func timeoutOf(err error) time.Duration {
	var timeout *retry.TimeoutError
	if errors.As(err, &timeout) {
		return timeout.Timeout
	}
	return 0
}

func (p Plan[T]) isGone(err error) bool { return p.Gone != nil && p.Gone(err) }

// shown renders a value for an error message.
func shown(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%+v", v)
	}
	if len(raw) > maxShownLen {
		return string(raw[:maxShownLen]) + "..."
	}
	return string(raw)
}

// NoRecord is the warning destroy gives when the resource has no adoption record: it was
// imported, or its state was written by an older version of the provider. what names the
// setting ("features of project X").
func NoRecord(what string) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddWarning("No recorded value for the "+what,
		"this resource has no adoption record (it was imported, or its state was written by an older version of the provider), "+
			"so destroying it leaves the "+what+" as Terraform last wrote it")
	return diags
}
