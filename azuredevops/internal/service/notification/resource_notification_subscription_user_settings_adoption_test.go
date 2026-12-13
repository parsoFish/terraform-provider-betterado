//go:build all || notification

package notification

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

func notificationUserSettingsAdoptionUser() *uuid.UUID {
	user := uuid.MustParse(notificationUserSettingsTestUser)
	return &user
}

func TestNotificationSubscriptionUserSettingsResource_Create_RecordsPriorChoice(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{}
	notificationUserSettingsTestPrior(mock, true) // the user was opted out before Terraform
	answer := false
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(false)).
		Return(&notificationapi.SubscriptionUserSettings{OptedOut: &answer}, nil).Times(1)

	plan := tfsdk.Plan{Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, false), Schema: schemaResp.Schema}
	state := tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}
	diags := r.create(notification07Ctx(), plan, store, &state)
	require.False(t, diags.HasError(), "%v", diags)
	assert.JSONEq(t, `{"opted_out":true}`, string(store[notificationUserSettingsPriorKey]))
}

func TestNotificationSubscriptionUserSettingsResource_Create_SubscriptionNotListedIsAnErrorAndWritesNothing(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{}
	empty := []notificationapi.NotificationSubscription{}
	mock.EXPECT().ListSubscriptions(gomock.Any(), notificationapi.ListSubscriptionsArgs{TargetId: notificationUserSettingsAdoptionUser()}).
		Return(&empty, nil).Times(1)
	plan := tfsdk.Plan{Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, true), Schema: schemaResp.Schema}
	state := tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}
	diags := r.create(notification07Ctx(), plan, store, &state)
	require.True(t, diags.HasError())
	assert.Empty(t, store)
}

func TestNotificationSubscriptionUserSettingsResource_Delete_PutsTheRecordedChoiceBackAndReadsItBack(t *testing.T) {
	r, mock, _ := notificationUserSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{notificationUserSettingsPriorKey: []byte(`{"opted_out":true}`)}
	answer := true
	gomock.InOrder(
		mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(true)).
			Return(&notificationapi.SubscriptionUserSettings{OptedOut: &answer}, nil),
		mock.EXPECT().ListSubscriptions(gomock.Any(), notificationapi.ListSubscriptionsArgs{TargetId: notificationUserSettingsAdoptionUser()}).
			Return(notificationUserSettingsTestListed(&answer, nil), nil),
	)
	diags := r.restore(notification07Ctx(), notificationUserSettingsTestModel(), store)
	require.False(t, diags.HasError(), "%v", diags)
}

func TestNotificationSubscriptionUserSettingsResource_Delete_RefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	r, mock, _ := notificationUserSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{notificationUserSettingsPriorKey: []byte(`{"opted_out":true}`)}
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(true)).
		Return(nil, notification07Boom()).Times(1)
	diags := r.restore(notification07Ctx(), notificationUserSettingsTestModel(), store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "opted_out")
}

func TestNotificationSubscriptionUserSettingsResource_Delete_ImportedResourceLeavesTheChoice(t *testing.T) {
	r, _, _ := notificationUserSettingsTestResource(t)
	diags := r.restore(notification07Ctx(), notificationUserSettingsTestModel(), notificationSubscriberFakePrivate{})
	assert.False(t, diags.HasError(), "%v", diags)
}

func notificationUserSettingsTestModel() notificationSubscriptionUserSettingsModel {
	return notificationSubscriptionUserSettingsModel{
		ID:             types.StringValue(notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser),
		SubscriptionID: types.StringValue(notificationUserSettingsTestSubscription),
		UserID:         types.StringValue(notificationUserSettingsTestUser),
		OptedOut:       types.BoolValue(false),
	}
}
