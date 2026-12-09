//go:build all || notification

package notification

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const notificationSubscriberTestID = "38554ab3-9894-475a-b85f-f4b5e3c6167b"

func notificationSubscriberTestUUID() uuid.UUID { return uuid.MustParse(notificationSubscriberTestID) }

func notificationSubscriberTestObject(pref, email, flags string) *notificationapi.NotificationSubscriber {
	id := notificationSubscriberTestUUID()
	p := notificationapi.NotificationSubscriberDeliveryPreference(pref)
	f := notificationapi.SubscriberFlags(flags)
	s := &notificationapi.NotificationSubscriber{Id: &id, DeliveryPreference: &p, Flags: &f}
	if email != "" {
		s.PreferredEmailAddress = &email
	}
	return s
}

func notificationSubscriberTestFastSettle(t *testing.T, timeout time.Duration) {
	t.Helper()
	oldTimeout, oldInterval := notificationSubscriberSettleTimeout, notificationSubscriberSettleInterval
	notificationSubscriberSettleTimeout, notificationSubscriberSettleInterval = timeout, time.Millisecond
	t.Cleanup(func() {
		notificationSubscriberSettleTimeout, notificationSubscriberSettleInterval = oldTimeout, oldInterval
	})
}

func notificationSubscriberTestClient(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockNotificationClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	return &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}, mock
}

func notificationSubscriberTestPlan(pref, email types.String) *notificationSubscriberModel {
	return &notificationSubscriberModel{
		ID:                    types.StringUnknown(),
		SubscriberID:          types.StringValue(notificationSubscriberTestID),
		DeliveryPreference:    pref,
		PreferredEmailAddress: email,
		Flags:                 types.StringUnknown(),
	}
}

func notificationSubscriberTestErr(status int, typeKey string) error {
	err := azuredevops.WrappedError{StatusCode: converter.Int(status), Message: converter.String("boom")}
	if typeKey != "" {
		err.TypeKey = converter.String(typeKey)
	}
	return err
}

// ── expand ────────────────────────────────────────────────────────────────────

func TestNotificationSubscriberExpand(t *testing.T) {
	t.Run("nothing configured sends nothing", func(t *testing.T) {
		assert.Nil(t, notificationSubscriberExpand(notificationSubscriberTestPlan(types.StringNull(), types.StringUnknown()), nil))
	})
	t.Run("both configured are sent", func(t *testing.T) {
		got := notificationSubscriberExpand(notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringValue("a@b.c")), nil)
		require.NotNil(t, got)
		assert.Equal(t, "noDelivery", string(*got.DeliveryPreference))
		assert.Equal(t, "a@b.c", *got.PreferredEmailAddress)
	})
	t.Run("an empty email is sent to clear the address", func(t *testing.T) {
		got := notificationSubscriberExpand(notificationSubscriberTestPlan(types.StringNull(), types.StringValue("")), nil)
		require.NotNil(t, got)
		assert.Equal(t, "", *got.PreferredEmailAddress)
		assert.Nil(t, got.DeliveryPreference)
	})
	t.Run("values already current are left out", func(t *testing.T) {
		current := notificationSubscriberTestObject("eachMember", "a@b.c", "isTeam")
		assert.Nil(t, notificationSubscriberExpand(notificationSubscriberTestPlan(types.StringValue("eachMember"), types.StringValue("a@b.c")), current))
		got := notificationSubscriberExpand(notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringValue("a@b.c")), current)
		require.NotNil(t, got)
		assert.Nil(t, got.PreferredEmailAddress)
		assert.Equal(t, "noDelivery", string(*got.DeliveryPreference))
	})
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestNotificationSubscriberFlatten(t *testing.T) {
	t.Run("all fields", func(t *testing.T) {
		got := notificationSubscriberFlatten(notificationSubscriberTestObject("preferredEmailAddress", "a@b.c", "isUser"), notificationSubscriberTestID, notificationSubscriberModel{})
		assert.Equal(t, notificationSubscriberTestID, got.ID.ValueString())
		assert.Equal(t, notificationSubscriberTestID, got.SubscriberID.ValueString())
		assert.Equal(t, "preferredEmailAddress", got.DeliveryPreference.ValueString())
		assert.Equal(t, "a@b.c", got.PreferredEmailAddress.ValueString())
		assert.Equal(t, "isUser", got.Flags.ValueString())
	})
	t.Run("omitted email is null, never unknown", func(t *testing.T) {
		got := notificationSubscriberFlatten(notificationSubscriberTestObject("eachMember", "", "isTeam"), notificationSubscriberTestID, *notificationSubscriberTestPlan(types.StringUnknown(), types.StringUnknown()))
		assert.True(t, got.PreferredEmailAddress.IsNull())
		assert.False(t, got.Flags.IsUnknown())
	})
	t.Run("a configured empty email round-trips", func(t *testing.T) {
		got := notificationSubscriberFlatten(notificationSubscriberTestObject("eachMember", "", "isTeam"), notificationSubscriberTestID, *notificationSubscriberTestPlan(types.StringNull(), types.StringValue("")))
		assert.False(t, got.PreferredEmailAddress.IsNull())
		assert.Equal(t, "", got.PreferredEmailAddress.ValueString())
	})
	t.Run("the requested id is kept as written", func(t *testing.T) {
		upper := "38554AB3-9894-475A-B85F-F4B5E3C6167B"
		got := notificationSubscriberFlatten(notificationSubscriberTestObject("eachMember", "", ""), upper, notificationSubscriberModel{})
		assert.Equal(t, upper, got.ID.ValueString())
		assert.Equal(t, upper, got.SubscriberID.ValueString())
	})
}

// ── create / update: state comes from the write, not from a follow-up read ────

func TestNotificationSubscriberCreate_StateFromWriteResponse(t *testing.T) {
	notificationSubscriberTestFastSettle(t, time.Minute)
	c, mock := notificationSubscriberTestClient(t)
	stale := notificationSubscriberTestObject("eachMember", "", "isTeam")
	fresh := notificationSubscriberTestObject("noDelivery", "a@b.c", "isTeam")

	// the prior GET, the PATCH, then the settle reads: the first one is served
	// stale by the service and must neither feed state nor end the wait.
	gomock.InOrder(
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args notificationapi.UpdateSubscriberArgs) (*notificationapi.NotificationSubscriber, error) {
				assert.Equal(t, notificationSubscriberTestUUID(), *args.SubscriberId)
				assert.Equal(t, "noDelivery", string(*args.UpdateParameters.DeliveryPreference))
				assert.Equal(t, "a@b.c", *args.UpdateParameters.PreferredEmailAddress)
				return fresh, nil
			},
		).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(1),
	)

	prior, state, err := notificationSubscriberAdopt(context.Background(), c, notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringValue("a@b.c")), notificationSubscriberAdoptHooks{})
	require.NoError(t, err)
	assert.Equal(t, notificationSubscriberPrior{DeliveryPreference: "eachMember"}, prior)
	assert.Equal(t, "noDelivery", state.DeliveryPreference.ValueString())
	assert.Equal(t, "a@b.c", state.PreferredEmailAddress.ValueString())
}

// The write's own response can carry the old settings: the wait must be for the
// values that were sent, and state must come from the read that served them.
func TestNotificationSubscriberCreate_StaleWriteResponse(t *testing.T) {
	notificationSubscriberTestFastSettle(t, time.Minute)
	c, mock := notificationSubscriberTestClient(t)
	stale := notificationSubscriberTestObject("eachMember", "", "isTeam")
	fresh := notificationSubscriberTestObject("noDelivery", "a@b.c", "isTeam")

	gomock.InOrder(
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(1),
	)

	_, state, err := notificationSubscriberAdopt(context.Background(), c, notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringValue("a@b.c")), notificationSubscriberAdoptHooks{})
	require.NoError(t, err)
	assert.Equal(t, "noDelivery", state.DeliveryPreference.ValueString())
	assert.Equal(t, "a@b.c", state.PreferredEmailAddress.ValueString())
}

func TestNotificationSubscriberCreate_NothingConfiguredOnlyAdopts(t *testing.T) {
	c, mock := notificationSubscriberTestClient(t)
	mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", "isTeam"), nil).Times(1)

	_, state, err := notificationSubscriberAdopt(context.Background(), c, notificationSubscriberTestPlan(types.StringUnknown(), types.StringUnknown()), notificationSubscriberAdoptHooks{})
	require.NoError(t, err)
	assert.Equal(t, "eachMember", state.DeliveryPreference.ValueString())
	assert.True(t, state.PreferredEmailAddress.IsNull())
}

func TestNotificationSubscriberCreate_Errors(t *testing.T) {
	t.Run("unknown subscriber", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusBadRequest, notificationSubscriberIdentityNotFoundKey))
		_, _, err := notificationSubscriberAdopt(context.Background(), c, notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringNull()), notificationSubscriberAdoptHooks{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), notificationSubscriberTestID)
	})
	t.Run("write refused", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", ""), nil)
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusForbidden, ""))
		_, _, err := notificationSubscriberAdopt(context.Background(), c, notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringNull()), notificationSubscriberAdoptHooks{})
		require.Error(t, err)
	})
}

func TestNotificationSubscriberUpdate_StateFromWriteResponse(t *testing.T) {
	notificationSubscriberTestFastSettle(t, time.Minute)
	c, mock := notificationSubscriberTestClient(t)
	gomock.InOrder(
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("noDelivery", "a@b.c", "isTeam"), nil).Times(1),
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args notificationapi.UpdateSubscriberArgs) (*notificationapi.NotificationSubscriber, error) {
				assert.Nil(t, args.UpdateParameters.PreferredEmailAddress, "an unchanged email is not resent")
				return notificationSubscriberTestObject("eachMember", "a@b.c", "isTeam"), nil
			},
		).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "a@b.c", "isTeam"), nil).Times(1),
	)
	state, err := notificationSubscriberUpdate(context.Background(), c, notificationSubscriberTestID,
		*notificationSubscriberTestPlan(types.StringValue("eachMember"), types.StringValue("a@b.c")))
	require.NoError(t, err)
	assert.Equal(t, "eachMember", state.DeliveryPreference.ValueString())
}

// ── settle ────────────────────────────────────────────────────────────────────

func TestNotificationSubscriberWaitFor(t *testing.T) {
	noDelivery := notificationapi.NotificationSubscriberDeliveryPreferenceValues.NoDelivery
	email := "a@b.c"
	want := &notificationapi.NotificationSubscriberUpdateParameters{DeliveryPreference: &noDelivery, PreferredEmailAddress: &email}
	stale := notificationSubscriberTestObject("eachMember", "", "")

	t.Run("times out with both values in the error", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, 20*time.Millisecond)
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).MinTimes(1)
		_, err := notificationSubscriberWaitFor(context.Background(), c, notificationSubscriberTestID, want)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "eachMember")
		assert.Contains(t, err.Error(), "noDelivery")
	})
	t.Run("stops when the context ends", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).AnyTimes()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := notificationSubscriberWaitFor(ctx, c, notificationSubscriberTestID, want)
		require.ErrorIs(t, err, context.Canceled)
	})
	t.Run("a read error stops the wait", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusForbidden, "")).Times(1)
		_, err := notificationSubscriberWaitFor(context.Background(), c, notificationSubscriberTestID, want)
		require.Error(t, err)
	})
	t.Run("returns the read that served the written values", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		fresh := notificationSubscriberTestObject("noDelivery", "a@b.c", "isTeam")
		gomock.InOrder(
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(2),
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(fresh, nil).Times(1),
		)
		got, err := notificationSubscriberWaitFor(context.Background(), c, notificationSubscriberTestID, want)
		require.NoError(t, err)
		assert.Same(t, fresh, got)
	})
	t.Run("only the values that were sent are compared", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		onlyPref := &notificationapi.NotificationSubscriberUpdateParameters{DeliveryPreference: &noDelivery}
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("noDelivery", "other@b.c", ""), nil).Times(1)
		_, err := notificationSubscriberWaitFor(context.Background(), c, notificationSubscriberTestID, onlyPref)
		require.NoError(t, err)
	})
}

// ── restore on destroy ────────────────────────────────────────────────────────

func TestNotificationSubscriberRestore(t *testing.T) {
	state := notificationSubscriberModel{ID: types.StringValue(notificationSubscriberTestID)}
	prior := &notificationSubscriberPrior{DeliveryPreference: "eachMember", PreferredEmailAddress: ""}

	t.Run("no record leaves the subscriber alone", func(t *testing.T) {
		c, _ := notificationSubscriberTestClient(t)
		require.NoError(t, notificationSubscriberRestore(context.Background(), c, state, nil))
	})
	t.Run("changed settings are put back", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("noDelivery", "a@b.c", ""), nil)
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args notificationapi.UpdateSubscriberArgs) (*notificationapi.NotificationSubscriber, error) {
				assert.Equal(t, "eachMember", string(*args.UpdateParameters.DeliveryPreference))
				assert.Equal(t, "", *args.UpdateParameters.PreferredEmailAddress)
				return notificationSubscriberTestObject("eachMember", "", ""), nil
			},
		)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", ""), nil)
		require.NoError(t, notificationSubscriberRestore(context.Background(), c, state, prior))
	})
	t.Run("a stale write response does not end the wait", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, time.Minute)
		c, mock := notificationSubscriberTestClient(t)
		changed := notificationSubscriberTestObject("preferredEmailAddress", "a@b.c", "")
		restored := notificationSubscriberTestObject("eachMember", "", "")
		gomock.InOrder(
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(changed, nil).Times(1),
			mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).Return(changed, nil).Times(1),
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(changed, nil).Times(2),
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(restored, nil).Times(1),
		)
		require.NoError(t, notificationSubscriberRestore(context.Background(), c, state, prior))
	})
	t.Run("never serving the restored values is an error", func(t *testing.T) {
		notificationSubscriberTestFastSettle(t, 20*time.Millisecond)
		c, mock := notificationSubscriberTestClient(t)
		changed := notificationSubscriberTestObject("preferredEmailAddress", "a@b.c", "")
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(changed, nil).MinTimes(2)
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).Return(changed, nil).Times(1)
		err := notificationSubscriberRestore(context.Background(), c, state, prior)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "preferredEmailAddress")
	})
	t.Run("already restored sends nothing", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", ""), nil)
		require.NoError(t, notificationSubscriberRestore(context.Background(), c, state, prior))
	})
	t.Run("a subscriber that is gone is not an error", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusBadRequest, notificationSubscriberIdentityNotFoundKey))
		require.NoError(t, notificationSubscriberRestore(context.Background(), c, state, prior))
	})
	t.Run("any other error is returned", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusInternalServerError, ""))
		require.Error(t, notificationSubscriberRestore(context.Background(), c, state, prior))
	})
}

type notificationSubscriberFakePrivate map[string][]byte

func (f notificationSubscriberFakePrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return f[key], nil
}

func (f notificationSubscriberFakePrivate) SetKey(_ context.Context, key string, v []byte) diag.Diagnostics {
	f[key] = v
	return nil
}

func TestNotificationSubscriberPrior_RoundTrip(t *testing.T) {
	ctx := context.Background()
	store := notificationSubscriberFakePrivate{}

	got, diags := notificationSubscriberLoadPrior(ctx, store)
	require.False(t, diags.HasError())
	assert.Nil(t, got, "nothing recorded for an imported subscriber")

	want := notificationSubscriberPrior{DeliveryPreference: "eachMember", PreferredEmailAddress: "a@b.c"}
	require.False(t, notificationSubscriberStorePrior(ctx, store, want).HasError())
	got, diags = notificationSubscriberLoadPrior(ctx, store)
	require.False(t, diags.HasError())
	require.NotNil(t, got)
	assert.Equal(t, want, *got)

	store[notificationSubscriberPriorKey] = []byte("{not json")
	_, diags = notificationSubscriberLoadPrior(ctx, store)
	assert.True(t, diags.HasError())
}

// ── schema validators ─────────────────────────────────────────────────────────

func TestNotificationSubscriberResource_SchemaValidators(t *testing.T) {
	ctx := context.Background()
	var resp resource.SchemaResponse
	(&notificationSubscriberResource{}).Schema(ctx, resource.SchemaRequest{}, &resp)

	check := func(attr, value string) bool {
		a, ok := resp.Schema.Attributes[attr]
		require.True(t, ok, attr)
		vs, ok := a.(interface{ StringValidators() []validator.String })
		require.True(t, ok, attr)
		for _, v := range vs.StringValidators() {
			r := validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &r)
			if r.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}
	for _, v := range []string{"noDelivery", "preferredEmailAddress", "eachMember", "useDefault"} {
		assert.True(t, check("delivery_preference", v), v)
	}
	for _, v := range []string{"", "none", "NoDelivery", "email"} {
		assert.False(t, check("delivery_preference", v), v)
	}
	assert.True(t, check("subscriber_id", notificationSubscriberTestID))
	assert.False(t, check("subscriber_id", "not-a-guid"))
	assert.False(t, check("subscriber_id", ""))
}

// ── read / delete / import handlers ───────────────────────────────────────────

func notificationSubscriberTestState(t *testing.T, id, pref string) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	var sResp resource.SchemaResponse
	(&notificationSubscriberResource{}).Schema(ctx, resource.SchemaRequest{}, &sResp)
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	raw := tftypes.NewValue(sResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":                      str(id),
		"subscriber_id":           str(id),
		"delivery_preference":     str(pref),
		"preferred_email_address": tftypes.NewValue(tftypes.String, nil),
		"flags":                   str(""),
	})
	return tfsdk.State{Schema: sResp.Schema, Raw: raw}
}

func TestNotificationSubscriberResource_Read(t *testing.T) {
	ctx := context.Background()

	t.Run("refreshes state", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("noDelivery", "a@b.c", "isUser"), nil)
		r := &notificationSubscriberResource{client: c}
		req := resource.ReadRequest{State: notificationSubscriberTestState(t, notificationSubscriberTestID, "eachMember")}
		resp := resource.ReadResponse{State: req.State}
		r.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
		var got notificationSubscriberModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, "noDelivery", got.DeliveryPreference.ValueString())
		assert.Equal(t, "a@b.c", got.PreferredEmailAddress.ValueString())
	})

	for name, err := range map[string]error{
		"404 removes the resource":                  notificationSubscriberTestErr(http.StatusNotFound, ""),
		"an identity that no longer exists removes": notificationSubscriberTestErr(http.StatusBadRequest, notificationSubscriberIdentityNotFoundKey),
	} {
		t.Run(name, func(t *testing.T) {
			c, mock := notificationSubscriberTestClient(t)
			mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, err)
			r := &notificationSubscriberResource{client: c}
			req := resource.ReadRequest{State: notificationSubscriberTestState(t, notificationSubscriberTestID, "eachMember")}
			resp := resource.ReadResponse{State: req.State}
			r.Read(ctx, req, &resp)
			require.False(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull())
		})
	}

	t.Run("another error is a diagnostic, never gone", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusForbidden, ""))
		r := &notificationSubscriberResource{client: c}
		req := resource.ReadRequest{State: notificationSubscriberTestState(t, notificationSubscriberTestID, "eachMember")}
		resp := resource.ReadResponse{State: req.State}
		r.Read(ctx, req, &resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestNotificationSubscriberResource_DeleteWithoutRecordMakesNoCall(t *testing.T) {
	ctx := context.Background()
	c, _ := notificationSubscriberTestClient(t) // a mock with no expectation: any call fails
	r := &notificationSubscriberResource{client: c}
	req := resource.DeleteRequest{State: notificationSubscriberTestState(t, notificationSubscriberTestID, "eachMember")}
	resp := resource.DeleteResponse{}
	r.Delete(ctx, req, &resp)
	assert.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
}

func TestNotificationSubscriberResource_ImportState(t *testing.T) {
	ctx := context.Background()
	r := &notificationSubscriberResource{}
	st := notificationSubscriberTestState(t, "x", "y")

	resp := resource.ImportStateResponse{State: st}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "nope"}, &resp)
	assert.True(t, resp.Diagnostics.HasError())

	resp = resource.ImportStateResponse{State: st}
	r.ImportState(ctx, resource.ImportStateRequest{ID: notificationSubscriberTestID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	var got notificationSubscriberModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, notificationSubscriberTestID, got.ID.ValueString())
	assert.Equal(t, notificationSubscriberTestID, got.SubscriberID.ValueString())
}

// ── data source ───────────────────────────────────────────────────────────────

func TestNotificationSubscriberDataSource_Read(t *testing.T) {
	ctx := context.Background()
	var sResp datasource.SchemaResponse
	(&notificationSubscriberDataSource{}).Schema(ctx, datasource.SchemaRequest{}, &sResp)
	null := func() tftypes.Value { return tftypes.NewValue(tftypes.String, nil) }
	raw := tftypes.NewValue(sResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":                      null(),
		"subscriber_id":           tftypes.NewValue(tftypes.String, notificationSubscriberTestID),
		"delivery_preference":     null(),
		"preferred_email_address": null(),
		"flags":                   null(),
	})

	t.Run("reads the settings", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", "deliveryPreferencesEditable, isTeam"), nil)
		d := &notificationSubscriberDataSource{client: c}
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: raw}}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, &resp)
		require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
		var got notificationSubscriberModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, notificationSubscriberTestID, got.ID.ValueString())
		assert.Equal(t, "eachMember", got.DeliveryPreference.ValueString())
		assert.True(t, got.PreferredEmailAddress.IsNull())
		assert.Equal(t, "deliveryPreferencesEditable, isTeam", got.Flags.ValueString())
	})

	t.Run("an unknown subscriber is an error", func(t *testing.T) {
		c, mock := notificationSubscriberTestClient(t)
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(nil, notificationSubscriberTestErr(http.StatusBadRequest, notificationSubscriberIdentityNotFoundKey))
		d := &notificationSubscriberDataSource{client: c}
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: raw}}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}
