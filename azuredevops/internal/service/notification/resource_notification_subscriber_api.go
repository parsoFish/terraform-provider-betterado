package notification

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// ── API calls ─────────────────────────────────────────────────────────────────

func notificationSubscriberIsGone(err error) bool {
	return utils.ResponseWasNotFound(err) || utils.ResponseWasTypeKey(err, notificationSubscriberIdentityNotFoundKey)
}

func notificationSubscriberGet(ctx context.Context, c *client.AggregatedClient, id string) (*notificationapi.NotificationSubscriber, error) {
	subscriberID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid subscriber id %q: %w", id, err)
	}
	return c.NotificationClient.GetSubscriber(ctx, notificationapi.GetSubscriberArgs{SubscriberId: &subscriberID})
}

// notificationSubscriberSettle bounds how long a write waits for the service to
// serve what it just wrote: a read straight after a write can return the old
// settings. They are variables so tests can shorten them.
var (
	notificationSubscriberSettleTimeout  = 60 * time.Second
	notificationSubscriberSettleInterval = 2 * time.Second
)

// notificationSubscriberPatch writes the settings and waits until a read serves
// what was written. The wait is for the values that were sent, never for the
// write's own response: that response can itself carry the old settings. The
// returned object is the read that matched, and state is built from it.
func notificationSubscriberPatch(ctx context.Context, c *client.AggregatedClient, id string, params *notificationapi.NotificationSubscriberUpdateParameters) (*notificationapi.NotificationSubscriber, error) {
	return notificationSubscriberPatchThen(ctx, c, id, params, nil)
}

// notificationSubscriberPatchThen is notificationSubscriberPatch with a hook that runs as soon
// as the service has accepted the write, before the wait that can still fail.
func notificationSubscriberPatchThen(ctx context.Context, c *client.AggregatedClient, id string, params *notificationapi.NotificationSubscriberUpdateParameters, written func()) (*notificationapi.NotificationSubscriber, error) {
	subscriberID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid subscriber id %q: %w", id, err)
	}
	if _, err := c.NotificationClient.UpdateSubscriber(ctx, notificationapi.UpdateSubscriberArgs{
		SubscriberId:     &subscriberID,
		UpdateParameters: params,
	}); err != nil {
		return nil, err
	}
	if written != nil {
		written()
	}
	return notificationSubscriberWaitFor(ctx, c, id, params)
}

// notificationSubscriberWaitFor polls the subscriber until it serves every value
// set in sent (a field left nil in sent is not compared) and returns that read.
// It stops with an error at the timeout, when the context ends, or on a read
// error.
func notificationSubscriberWaitFor(ctx context.Context, c *client.AggregatedClient, id string, sent *notificationapi.NotificationSubscriberUpdateParameters) (*notificationapi.NotificationSubscriber, error) {
	deadline := time.Now().Add(notificationSubscriberSettleTimeout)
	for {
		got, err := notificationSubscriberGet(ctx, c, id)
		if err != nil {
			return nil, fmt.Errorf("waiting for subscriber %s to reflect the write: %w", id, err)
		}
		if notificationSubscriberServes(got, sent) {
			return got, nil
		}
		if !time.Now().Before(deadline) {
			have := notificationSubscriberPriorOf(got)
			return nil, fmt.Errorf("subscriber %s still serves delivery preference %q and email %q after %s; the write sent %s",
				id, have.DeliveryPreference, have.PreferredEmailAddress,
				notificationSubscriberSettleTimeout, notificationSubscriberDescribeSent(sent))
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for subscriber %s to reflect the write: %w", id, ctx.Err())
		case <-time.After(notificationSubscriberSettleInterval):
		}
	}
}

// notificationSubscriberServes reports whether s carries every value set in sent.
func notificationSubscriberServes(s *notificationapi.NotificationSubscriber, sent *notificationapi.NotificationSubscriberUpdateParameters) bool {
	if sent == nil {
		return true
	}
	if sent.DeliveryPreference != nil && !notificationSubscriberPreferenceIs(s, string(*sent.DeliveryPreference)) {
		return false
	}
	if sent.PreferredEmailAddress != nil && !notificationSubscriberEmailIs(s, *sent.PreferredEmailAddress) {
		return false
	}
	return true
}

func notificationSubscriberDescribeSent(sent *notificationapi.NotificationSubscriberUpdateParameters) string {
	pref, email := "(unchanged)", "(unchanged)"
	if sent.DeliveryPreference != nil {
		pref = fmt.Sprintf("%q", string(*sent.DeliveryPreference))
	}
	if sent.PreferredEmailAddress != nil {
		email = fmt.Sprintf("%q", *sent.PreferredEmailAddress)
	}
	return fmt.Sprintf("delivery preference %s and email %s", pref, email)
}

// notificationSubscriberCreate adopts the subscriber: it records the settings
// found, applies the configured ones and returns state built from the write's
// own settled read (the service can serve a stale read straight after a write,
// and a stale write response).
func notificationSubscriberCreate(ctx context.Context, c *client.AggregatedClient, plan *notificationSubscriberModel) (notificationSubscriberPrior, *notificationSubscriberModel, error) {
	return notificationSubscriberAdopt(ctx, c, plan, notificationSubscriberAdoptHooks{})
}

// notificationSubscriberAdoptHooks are the points of an adoption where the resource saves what
// would be lost if a later step failed. Both are optional.
type notificationSubscriberAdoptHooks struct {
	// recorded runs once the existing settings are read, before anything is written.
	recorded func(prior notificationSubscriberPrior) error
	// written runs as soon as the service accepted the write, before the wait that can fail.
	written func()
}

// notificationSubscriberAdopt is notificationSubscriberCreate with hooks, so that the record and
// the state are saved before the wait that follows the write.
func notificationSubscriberAdopt(ctx context.Context, c *client.AggregatedClient, plan *notificationSubscriberModel, hooks notificationSubscriberAdoptHooks) (notificationSubscriberPrior, *notificationSubscriberModel, error) {
	id := plan.SubscriberID.ValueString()
	current, err := notificationSubscriberGet(ctx, c, id)
	if err != nil {
		return notificationSubscriberPrior{}, nil, fmt.Errorf("reading subscriber %s: %w", id, err)
	}
	prior := notificationSubscriberPriorOf(current)
	if hooks.recorded != nil {
		if err := hooks.recorded(prior); err != nil {
			return prior, nil, err
		}
	}

	params := notificationSubscriberExpand(plan, current)
	result := current
	if params != nil {
		result, err = notificationSubscriberPatchThen(ctx, c, id, params, hooks.written)
		if err != nil {
			return prior, nil, fmt.Errorf("updating subscriber %s: %w", id, err)
		}
	}
	state := notificationSubscriberFlatten(result, id, *plan)
	return prior, &state, nil
}

// notificationSubscriberUpdate sends only the attributes that differ from the
// current service values and returns state built from the read that served the write.
func notificationSubscriberUpdate(ctx context.Context, c *client.AggregatedClient, id string, plan notificationSubscriberModel) (*notificationSubscriberModel, error) {
	current, err := notificationSubscriberGet(ctx, c, id)
	if err != nil {
		return nil, fmt.Errorf("reading subscriber %s: %w", id, err)
	}
	result := current
	if params := notificationSubscriberExpand(&plan, current); params != nil {
		result, err = notificationSubscriberPatch(ctx, c, id, params)
		if err != nil {
			return nil, fmt.Errorf("updating subscriber %s: %w", id, err)
		}
	}
	state := notificationSubscriberFlatten(result, id, plan)
	return &state, nil
}

// notificationSubscriberRestore puts back the settings recorded by Create. A
// subscriber without a record (imported) or that no longer exists is left alone.
func notificationSubscriberRestore(ctx context.Context, c *client.AggregatedClient, state notificationSubscriberModel, prior *notificationSubscriberPrior) error {
	if prior == nil {
		return nil
	}
	id := state.ID.ValueString()
	current, err := notificationSubscriberGet(ctx, c, id)
	if err != nil {
		if notificationSubscriberIsGone(err) {
			return nil
		}
		return fmt.Errorf("reading subscriber %s: %w", id, err)
	}

	params := &notificationapi.NotificationSubscriberUpdateParameters{}
	changed := false
	if prior.DeliveryPreference != "" && !notificationSubscriberPreferenceIs(current, prior.DeliveryPreference) {
		pref := notificationapi.NotificationSubscriberDeliveryPreference(prior.DeliveryPreference)
		params.DeliveryPreference = &pref
		changed = true
	}
	if !notificationSubscriberEmailIs(current, prior.PreferredEmailAddress) {
		email := prior.PreferredEmailAddress
		params.PreferredEmailAddress = &email
		changed = true
	}
	if !changed {
		return nil
	}
	if _, err := notificationSubscriberPatch(ctx, c, id, params); err != nil {
		if notificationSubscriberIsGone(err) {
			return nil
		}
		return fmt.Errorf("restoring subscriber %s: %w", id, err)
	}
	return nil
}

// ── expand / flatten ──────────────────────────────────────────────────────────

func notificationSubscriberPriorOf(s *notificationapi.NotificationSubscriber) notificationSubscriberPrior {
	prior := notificationSubscriberPrior{}
	if s == nil {
		return prior
	}
	if s.DeliveryPreference != nil {
		prior.DeliveryPreference = string(*s.DeliveryPreference)
	}
	if s.PreferredEmailAddress != nil {
		prior.PreferredEmailAddress = *s.PreferredEmailAddress
	}
	return prior
}

func notificationSubscriberPreferenceIs(s *notificationapi.NotificationSubscriber, want string) bool {
	return s != nil && s.DeliveryPreference != nil && string(*s.DeliveryPreference) == want
}

func notificationSubscriberEmailIs(s *notificationapi.NotificationSubscriber, want string) bool {
	have := ""
	if s != nil && s.PreferredEmailAddress != nil {
		have = *s.PreferredEmailAddress
	}
	return have == want
}

// notificationSubscriberExpand builds the PATCH body from the configured
// attributes. With a current subscriber, attributes already at the wanted value
// are left out. It returns nil when there is nothing to send.
func notificationSubscriberExpand(plan *notificationSubscriberModel, current *notificationapi.NotificationSubscriber) *notificationapi.NotificationSubscriberUpdateParameters {
	params := &notificationapi.NotificationSubscriberUpdateParameters{}
	changed := false

	if !plan.DeliveryPreference.IsNull() && !plan.DeliveryPreference.IsUnknown() {
		want := plan.DeliveryPreference.ValueString()
		if current == nil || !notificationSubscriberPreferenceIs(current, want) {
			pref := notificationapi.NotificationSubscriberDeliveryPreference(want)
			params.DeliveryPreference = &pref
			changed = true
		}
	}
	if !plan.PreferredEmailAddress.IsNull() && !plan.PreferredEmailAddress.IsUnknown() {
		want := plan.PreferredEmailAddress.ValueString()
		if current == nil || !notificationSubscriberEmailIs(current, want) {
			params.PreferredEmailAddress = &want
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return params
}

// notificationSubscriberFlatten maps the service object onto the state model.
// Every computed attribute is given a known value. An email the service omits
// keeps a configured empty string so that clearing the address round-trips.
func notificationSubscriberFlatten(s *notificationapi.NotificationSubscriber, id string, prev notificationSubscriberModel) notificationSubscriberModel {
	out := notificationSubscriberModel{
		ID:                    types.StringValue(id),
		SubscriberID:          types.StringValue(id),
		DeliveryPreference:    types.StringNull(),
		PreferredEmailAddress: types.StringNull(),
		Flags:                 types.StringNull(),
	}
	if s == nil {
		return out
	}
	if s.DeliveryPreference != nil {
		out.DeliveryPreference = types.StringValue(string(*s.DeliveryPreference))
	}
	switch {
	case s.PreferredEmailAddress != nil && *s.PreferredEmailAddress != "":
		out.PreferredEmailAddress = types.StringValue(*s.PreferredEmailAddress)
	case !prev.PreferredEmailAddress.IsNull() && !prev.PreferredEmailAddress.IsUnknown() && prev.PreferredEmailAddress.ValueString() == "":
		out.PreferredEmailAddress = types.StringValue("")
	}
	if s.Flags != nil {
		out.Flags = types.StringValue(string(*s.Flags))
	}
	return out
}
