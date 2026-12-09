//go:build all || notification

package notification

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// A wait that fails after the service accepted the write must not lose the record or the
// subscriber: the record is saved before the write and the state as soon as it is accepted.
func TestNotificationSubscriberAdopt_RecordsBeforeTheWriteAndKeepsStateWhenTheWaitFails(t *testing.T) {
	notificationSubscriberTestFastSettle(t, 20*time.Millisecond)
	c, mock := notificationSubscriberTestClient(t)
	stale := notificationSubscriberTestObject("eachMember", "", "isTeam")
	var events []string

	gomock.InOrder(
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).Times(1),
		mock.EXPECT().UpdateSubscriber(gomock.Any(), gomock.Any()).DoAndReturn(func(context.Context, any) (any, error) {
			events = append(events, "write")
			return stale, nil
		}).Times(1),
		mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(stale, nil).MinTimes(1), // never shows the write
	)
	var recorded notificationSubscriberPrior
	_, state, err := notificationSubscriberAdopt(context.Background(), c,
		notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringNull()),
		notificationSubscriberAdoptHooks{
			recorded: func(p notificationSubscriberPrior) error {
				recorded = p
				events = append(events, "recorded")
				return nil
			},
			written: func() { events = append(events, "written") },
		})
	require.Error(t, err, "a write the service never shows is an error")
	assert.Nil(t, state)
	assert.Equal(t, []string{"recorded", "write", "written"}, events)
	assert.Equal(t, "eachMember", recorded.DeliveryPreference, "the settings found at adoption are what is recorded")
}

func TestNotificationSubscriberAdopt_RecordFailureStopsBeforeTheWrite(t *testing.T) {
	c, mock := notificationSubscriberTestClient(t)
	mock.EXPECT().GetSubscriber(gomock.Any(), gomock.Any()).Return(notificationSubscriberTestObject("eachMember", "", "isTeam"), nil).Times(1)
	// no UpdateSubscriber expectation: a write would fail the test
	_, _, err := notificationSubscriberAdopt(context.Background(), c,
		notificationSubscriberTestPlan(types.StringValue("noDelivery"), types.StringNull()),
		notificationSubscriberAdoptHooks{recorded: func(notificationSubscriberPrior) error { return errors.New("no record") }})
	require.Error(t, err)
}
