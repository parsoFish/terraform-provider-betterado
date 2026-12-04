//go:build all || notification

package notification

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	notificationUserSettingsTestSubscription = "ms.vss-build.build-requested-personal-subscription"
	notificationUserSettingsTestUser         = "49e26c2f-ec33-6e72-b494-dedb0aee09e1"
)

func notificationUserSettingsTestSchema(t *testing.T) (*notificationSubscriptionUserSettingsResource, resource.SchemaResponse) {
	t.Helper()
	r := &notificationSubscriptionUserSettingsResource{}
	var resp resource.SchemaResponse
	r.Schema(notification07Ctx(), resource.SchemaRequest{}, &resp)
	return r, resp
}

func notificationUserSettingsTestRaw(t *testing.T, resp resource.SchemaResponse, id, optedOut interface{}) tftypes.Value {
	t.Helper()
	values := map[string]tftypes.Value{
		"subscription_id": tftypes.NewValue(tftypes.String, notificationUserSettingsTestSubscription),
		"user_id":         tftypes.NewValue(tftypes.String, notificationUserSettingsTestUser),
		"id":              tftypes.NewValue(tftypes.String, id),
		"opted_out":       tftypes.NewValue(tftypes.Bool, optedOut),
	}
	return notification07Object(t, resp.Schema.Type().TerraformType(notification07Ctx()), values)
}

func notificationUserSettingsTestResource(t *testing.T) (*notificationSubscriptionUserSettingsResource, *azdosdkmocks.MockNotificationClient, resource.SchemaResponse) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	r, schemaResp := notificationUserSettingsTestSchema(t)
	r.client = &client.AggregatedClient{NotificationClient: mock, Ctx: notification07Ctx()}
	return r, mock, schemaResp
}

func notificationUserSettingsTestArgs(optedOut bool) notificationapi.UpdateSubscriptionUserSettingsArgs {
	subscription := notificationUserSettingsTestSubscription
	user := uuid.MustParse(notificationUserSettingsTestUser)
	return notificationapi.UpdateSubscriptionUserSettingsArgs{
		SubscriptionId: &subscription,
		UserId:         &user,
		UserSettings:   &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut},
	}
}

func TestNotificationSubscriptionUserSettingsResource_Schema(t *testing.T) {
	_, resp := notificationUserSettingsTestSchema(t)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(notification07Ctx()).HasError())
	for _, name := range []string{"id", "subscription_id", "user_id", "opted_out"} {
		assert.Contains(t, resp.Schema.Attributes, name)
	}
	assert.True(t, resp.Schema.Attributes["opted_out"].IsRequired())
}

func TestNotificationSubscriptionUserSettingsResource_Create_UsesWriteResponse(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	// The write answers opted out; no GetSubscription is expected (gomock fails on an
	// unexpected call): a read straight after the write could still serve the old value.
	answer := true
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(true)).
		Return(&notificationapi.SubscriptionUserSettings{OptedOut: &answer}, nil).Times(1)

	req := resource.CreateRequest{Plan: tfsdk.Plan{
		Raw:    notificationUserSettingsTestRaw(t, schemaResp, nil, true),
		Schema: schemaResp.Schema,
	}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, nil)}}
	r.Create(notification07Ctx(), req, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionUserSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, notificationUserSettingsTestSubscription+"/"+notificationUserSettingsTestUser, got.ID.ValueString())
	assert.True(t, got.OptedOut.ValueBool())
}

func TestNotificationSubscriptionUserSettingsResource_Update_UsesWriteResponse(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	answer := false
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(false)).
		Return(&notificationapi.SubscriptionUserSettings{OptedOut: &answer}, nil).Times(1)

	id := notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser
	req := resource.UpdateRequest{
		Plan:  tfsdk.Plan{Raw: notificationUserSettingsTestRaw(t, schemaResp, id, false), Schema: schemaResp.Schema},
		State: tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, id, true), Schema: schemaResp.Schema},
	}
	resp := resource.UpdateResponse{State: tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, id, true), Schema: schemaResp.Schema}}
	r.Update(notification07Ctx(), req, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionUserSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.False(t, got.OptedOut.ValueBool())
}

func TestNotificationSubscriptionUserSettingsResource_Create_Error(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(true)).
		Return(nil, notification07Boom()).Times(1)

	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, true), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: notificationUserSettingsTestRaw(t, schemaResp, nil, nil)}}
	r.Create(notification07Ctx(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func notificationUserSettingsTestRead(t *testing.T, sub *notificationapi.NotificationSubscription, getErr error, priorOptedOut interface{}) resource.ReadResponse {
	t.Helper()
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	subscription := notificationUserSettingsTestSubscription
	mock.EXPECT().GetSubscription(gomock.Any(), notificationapi.GetSubscriptionArgs{SubscriptionId: &subscription}).
		Return(sub, getErr).Times(1)

	id := notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser
	raw := notificationUserSettingsTestRaw(t, schemaResp, id, priorOptedOut)
	req := resource.ReadRequest{State: tfsdk.State{Raw: raw, Schema: schemaResp.Schema}}
	resp := resource.ReadResponse{State: tfsdk.State{Raw: raw.Copy(), Schema: schemaResp.Schema}}
	r.Read(notification07Ctx(), req, &resp)
	return resp
}

func TestNotificationSubscriptionUserSettingsResource_Read(t *testing.T) {
	optedOut := true
	resp := notificationUserSettingsTestRead(t, &notificationapi.NotificationSubscription{
		UserSettings: &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut},
	}, nil, false)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionUserSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.True(t, got.OptedOut.ValueBool(), "drift to opted out must be read back")
}

func TestNotificationSubscriptionUserSettingsResource_Read_NotFound(t *testing.T) {
	resp := notificationUserSettingsTestRead(t, nil, notification07NotFound(), false)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")
}

func TestNotificationSubscriptionUserSettingsResource_Read_PendingDeletion(t *testing.T) {
	status := notificationapi.SubscriptionStatusValues.PendingDeletion
	resp := notificationUserSettingsTestRead(t, &notificationapi.NotificationSubscription{Status: &status}, nil, false)
	require.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestNotificationSubscriptionUserSettingsResource_Read_OtherErrorIsNotGone(t *testing.T) {
	resp := notificationUserSettingsTestRead(t, nil, notification07Boom(), false)
	require.True(t, resp.Diagnostics.HasError(), "a non-404 error must surface")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestNotificationSubscriptionUserSettingsResource_Read_NoSettingsKeepsState(t *testing.T) {
	resp := notificationUserSettingsTestRead(t, &notificationapi.NotificationSubscription{}, nil, true)
	require.False(t, resp.Diagnostics.HasError())
	var got notificationSubscriptionUserSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.True(t, got.OptedOut.ValueBool())
}

func TestNotificationSubscriptionUserSettingsResource_Read_NoSettingsAfterImportFails(t *testing.T) {
	resp := notificationUserSettingsTestRead(t, &notificationapi.NotificationSubscription{}, nil, nil)
	require.True(t, resp.Diagnostics.HasError(), "an imported subscription without user settings cannot be managed")
}

func TestNotificationSubscriptionUserSettingsResource_Delete_OptsBackIn(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	answer := false
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(false)).
		Return(&notificationapi.SubscriptionUserSettings{OptedOut: &answer}, nil).Times(1)

	id := notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser
	req := resource.DeleteRequest{State: tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, id, true), Schema: schemaResp.Schema}}
	var resp resource.DeleteResponse
	r.Delete(notification07Ctx(), req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotificationSubscriptionUserSettingsResource_Delete_Error(t *testing.T) {
	r, mock, schemaResp := notificationUserSettingsTestResource(t)
	mock.EXPECT().UpdateSubscriptionUserSettings(gomock.Any(), notificationUserSettingsTestArgs(false)).
		Return(nil, notification07Boom()).Times(1)

	id := notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser
	req := resource.DeleteRequest{State: tfsdk.State{Raw: notificationUserSettingsTestRaw(t, schemaResp, id, true), Schema: schemaResp.Schema}}
	var resp resource.DeleteResponse
	r.Delete(notification07Ctx(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSubscriptionUserSettingsResource_ImportState(t *testing.T) {
	r, _, schemaResp := notificationUserSettingsTestResource(t)
	empty := notificationUserSettingsTestRaw(t, schemaResp, nil, nil)

	id := notificationUserSettingsTestSubscription + "/" + notificationUserSettingsTestUser
	resp := resource.ImportStateResponse{State: tfsdk.State{Raw: empty, Schema: schemaResp.Schema}}
	r.ImportState(notification07Ctx(), resource.ImportStateRequest{ID: id}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSubscriptionUserSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, notificationUserSettingsTestSubscription, got.SubscriptionID.ValueString())
	assert.Equal(t, notificationUserSettingsTestUser, got.UserID.ValueString())

	for _, bad := range []string{"", "nouser", "sub/", "/" + notificationUserSettingsTestUser, "sub/not-a-guid"} {
		badResp := resource.ImportStateResponse{State: tfsdk.State{Raw: empty, Schema: schemaResp.Schema}}
		r.ImportState(notification07Ctx(), resource.ImportStateRequest{ID: bad}, &badResp)
		assert.True(t, badResp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestNotificationUserSettingsParseID(t *testing.T) {
	sub, user, err := notificationUserSettingsParseID("a/b/" + notificationUserSettingsTestUser)
	require.NoError(t, err)
	assert.Equal(t, "a/b", sub, "the user id is the last segment")
	assert.Equal(t, notificationUserSettingsTestUser, user)
}

func TestNotificationSubscriptionUserSettingsResource_UserIDValidator(t *testing.T) {
	_, resp := notificationUserSettingsTestSchema(t)
	validators := resp.Schema.Attributes["user_id"].(interface {
		StringValidators() []validator.String
	}).StringValidators()
	require.NotEmpty(t, validators)

	check := func(value string) bool {
		var out validator.StringResponse
		for _, v := range validators {
			v.ValidateString(notification07Ctx(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &out)
		}
		return !out.Diagnostics.HasError()
	}
	assert.True(t, check(notificationUserSettingsTestUser))
	for _, bad := range []string{"", "not-a-guid", "49e26c2f-ec33-6e72-b494", notificationUserSettingsTestUser + "0"} {
		assert.False(t, check(bad), "%q must be rejected", bad)
	}
}
