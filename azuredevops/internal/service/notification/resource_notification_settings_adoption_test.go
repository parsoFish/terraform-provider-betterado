//go:build all || notification

package notification

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
)

func TestNotificationSettingsResource_Create_RecordsPriorAndKeepsStateWhenSettleFails(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{}
	// The prior read, then the write, then reads that never show it.
	gomock.InOrder(
		mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
			Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember")}, nil),
		mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
			Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery")}, nil),
	)
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember")}, nil).MinTimes(1)

	plan := tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}
	state := tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}
	diags := r.create(notification07Ctx(), plan, store, &state)

	require.True(t, diags.HasError(), "a write the service never shows is an error")
	assert.JSONEq(t, `{"preference":"eachMember"}`, string(store[notificationSettingsPriorKey]), "the value found at adoption is recorded")
	require.False(t, state.Raw.IsNull(), "state is saved before the settle so the record is not lost")
	var got notificationSettingsModel
	require.False(t, state.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, notificationSettingsID, got.ID.ValueString())
}

func TestNotificationSettingsResource_Create_ReadFailureBeforeWriteWritesNothing(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{}
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).Return(nil, notification07Boom()).Times(1)
	plan := tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}
	state := tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}
	diags := r.create(notification07Ctx(), plan, store, &state)
	require.True(t, diags.HasError())
	assert.Empty(t, store)
	var got notificationSettingsModel
	require.False(t, state.Get(notification07Ctx(), &got).HasError())
	assert.True(t, got.ID.IsNull(), "nothing was written, so nothing is tracked")
}

func TestNotificationSettingsResource_Delete_PutsTheRecordedValueBackAndReadsItBack(t *testing.T) {
	r, mock, _ := notificationSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{notificationSettingsPriorKey: []byte(`{"preference":"noDelivery"}`)}
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery")}, nil).Times(1)
	// Reads: the settle (three in a row) and the read-back that confirms.
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery")}, nil).
		Times(notificationSettingsSettleReads + 1)
	diags := r.restore(notification07Ctx(), store)
	assert.False(t, diags.HasError(), "%v", diags)
}

func TestNotificationSettingsResource_Delete_RefusedRestoreReturnsTheAPIMessage(t *testing.T) {
	r, mock, _ := notificationSettingsTestResource(t)
	store := notificationSubscriberFakePrivate{notificationSettingsPriorKey: []byte(`{"preference":"noDelivery"}`)}
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).Return(nil, notification07Boom()).Times(1)
	diags := r.restore(notification07Ctx(), store)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "noDelivery")
}

func TestNotificationSettingsResource_Delete_ImportedResourceLeavesTheValue(t *testing.T) {
	r, _, _ := notificationSettingsTestResource(t)
	// No expectations: any call to the service fails the test.
	diags := r.restore(notification07Ctx(), notificationSubscriberFakePrivate{})
	assert.False(t, diags.HasError(), "%v", diags)
}
