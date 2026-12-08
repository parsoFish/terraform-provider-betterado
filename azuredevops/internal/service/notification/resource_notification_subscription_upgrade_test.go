//go:build all || resource_notification_subscription

package notification

import (
	"context"
	"testing"

	"github.com/google/uuid"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/upgradetest"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

var (
	notifSubUpgradeProject    = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	notifSubUpgradeCollection = "{\"clauses\":[],\"groups\":[],\"maxGroupLevel\":0}"
)

// notifSubUpgradeAPI is the subscription as the service holds it for the rehearsal's group
// subscription: a Group channel that returns no address (the service discards one while
// useCustomAddress is false) and, for an unfiltered subscription, one empty placeholder clause.
func notifSubUpgradeAPI() *notificationapi.NotificationSubscription {
	status := notificationapi.SubscriptionStatusValues.Enabled
	return &notificationapi.NotificationSubscription{
		Id:     converter.String("892726"),
		Status: &status,
		Channel: &notificationapi.ISubscriptionChannel{
			Type: converter.String("Group"), UseCustomAddress: converter.Bool(false),
		},
		Filter: &notificationapi.ISubscriptionFilter{
			Type: converter.String("Expression"), EventType: converter.String("ms.vss-work.workitem-changed-event"),
			Criteria: &notificationapi.ExpressionFilterModel{
				Clauses: &[]notificationapi.ExpressionFilterClause{{
					FieldName: converter.String(""), Index: converter.Int(1), LogicalOperator: converter.String(""),
					Operator: converter.String("="), Value: converter.String(""),
				}},
				Groups:        &[]notificationapi.ExpressionFilterGroup{},
				MaxGroupLevel: converter.Int(0),
			},
		},
		Subscriber: &webapi.IdentityRef{Id: converter.String("17322c13-6717-44ce-b225-be441c951738")},
		Scope:      &notificationapi.SubscriptionScope{Id: &notifSubUpgradeProject, Type: converter.String("project")},
	}
}

// notifSubUpgradeCase is a 2.0.2 subscription: the state 2.0.2 wrote (with the address and the
// criteria echoed from the configuration) and the configuration that made it.
func notifSubUpgradeCase(t *testing.T) upgradetest.Case {
	t.Helper()
	// The service keeps what an update writes: the address appears once useCustomAddress is set.
	held := notifSubUpgradeAPI()
	nc := azdosdkmocks.NewMockNotificationClient(gomock.NewController(t))
	nc.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(held, nil).AnyTimes()
	nc.EXPECT().UpdateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args notificationapi.UpdateSubscriptionArgs) (*notificationapi.NotificationSubscription, error) {
			if ch := args.UpdateParameters.Channel; ch != nil {
				held.Channel.UseCustomAddress = ch.UseCustomAddress
				held.Channel.Address = ch.Address
			}
			return held, nil
		},
	).AnyTimes()
	return upgradetest.Case{
		NewResource: NewNotificationSubscriptionResource,
		Client:      &client.AggregatedClient{NotificationClient: nc, Ctx: context.Background()},
		State: map[string]any{
			"id": "892726", "project_id": notifSubUpgradeProject.String(),
			"subscription_type": "ms.vss-work.workitem-changed-event", "subscriber_id": "17322c13-6717-44ce-b225-be441c951738",
			"channel_type": "Group", "channel_address": "made-up-channel",
			"filter_type": "Expression", "filter_criteria": notifSubUpgradeCollection, "status": "enabled",
		},
		Config: map[string]any{
			"project_id":        notifSubUpgradeProject.String(),
			"subscription_type": "ms.vss-work.workitem-changed-event", "subscriber_id": "17322c13-6717-44ce-b225-be441c951738",
			"channel_type": "Group", "channel_address": "made-up-channel",
			"filter_criteria": notifSubUpgradeCollection,
		},
	}
}

// Criteria with no clause and the service's one empty placeholder clause are the same criteria.
func TestNotificationSubscriptionUpgrade_emptyCriteriaPlanNothing(t *testing.T) {
	c := notifSubUpgradeCase(t)
	delete(c.Config, "channel_address")
	delete(c.State, "channel_address")
	upgradetest.AssertEmptyPlan(t, c)
}

// 2.0.2 sent no custom-address flag, so the service discarded channel_address and returned none.
// This release sends it: the first plan says so (an update of the flag and the address), and the
// plan after the apply is empty. That is the one change an upgrade shows for such a subscription.
func TestNotificationSubscriptionUpgrade_channelAddressTakesEffectOnce(t *testing.T) {
	c := notifSubUpgradeCase(t)
	first := upgradetest.Run(t, c)
	assert.Empty(t, first.Errors)
	assert.Empty(t, first.RequiresReplace)
	assert.Contains(t, first.Diffs, "channel_use_custom_address", "the plan shows that the address now takes effect:\n%s", first)
	assert.NotContains(t, first.Diffs, "filter_criteria", "equal criteria are not a change:\n%s", first)
}

// The one change settles: after the apply the plan is empty.
func TestNotificationSubscriptionUpgrade_channelAddressSettlesAfterOneApply(t *testing.T) {
	first, second := upgradetest.Settles(t, notifSubUpgradeCase(t))
	assert.Contains(t, first.Diffs, "channel_use_custom_address")
	assert.True(t, second.Empty(), "the plan after the apply must be empty:\n%s", second)
}

// Placeholder criteria equal criteria with no clause, and nothing more: a real condition is a
// difference between the configuration and the service.
func TestNotificationSubscriptionUpgrade_realConditionIsNotHidden(t *testing.T) {
	api := notifSubUpgradeAPI().Filter.Criteria
	assert.True(t, notifSubCriteriaSemanticallyEqual(notifSubUpgradeCollection, api))
	assert.True(t, notifSubCriteriaSemanticallyEqual(`{"clauses":[{"fieldName":"","value":""}],"groups":[],"maxGroupLevel":0}`, api))

	(*api.Clauses)[0].FieldName = converter.String("System.State")
	(*api.Clauses)[0].Value = converter.String("Active")
	assert.False(t, notifSubCriteriaSemanticallyEqual(notifSubUpgradeCollection, api), "a condition the configuration lacks is drift")
}

// A clause that names an operator or a logical operator is a condition, however empty its field
// and value are: only the service's own placeholder is not.
func TestNotificationSubscriptionUpgrade_operatorsMakeAClauseARealCondition(t *testing.T) {
	api := notifSubUpgradeAPI().Filter.Criteria
	assert.True(t, notifSubCriteriaIsPlaceholder(api))

	(*api.Clauses)[0].Operator = converter.String("Contains")
	assert.False(t, notifSubCriteriaIsPlaceholder(api), "a non-default operator is a condition")

	api = notifSubUpgradeAPI().Filter.Criteria
	(*api.Clauses)[0].LogicalOperator = converter.String("And")
	assert.False(t, notifSubCriteriaIsPlaceholder(api), "a logical operator is a condition")
}
