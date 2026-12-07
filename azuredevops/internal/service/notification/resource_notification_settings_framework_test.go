//go:build all || notification

package notification

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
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

func notificationSettingsTestPreference(p notificationapi.DefaultGroupDeliveryPreference) *notificationapi.DefaultGroupDeliveryPreference {
	return &p
}

func notificationSettingsTestResource(t *testing.T) (*notificationSettingsResource, *azdosdkmocks.MockNotificationClient, resource.SchemaResponse) {
	t.Helper()
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	r := &notificationSettingsResource{
		client:         &client.AggregatedClient{NotificationClient: mock, Ctx: notification07Ctx()},
		settleInterval: time.Millisecond,
		settleTimeout:  250 * time.Millisecond,
	}
	var schemaResp resource.SchemaResponse
	r.Schema(notification07Ctx(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Schema.ValidateImplementation(notification07Ctx()).HasError())
	return r, mock, schemaResp
}

func notificationSettingsTestRaw(t *testing.T, resp resource.SchemaResponse, id, preference interface{}) tftypes.Value {
	t.Helper()
	return notification07Object(t, resp.Schema.Type().TerraformType(notification07Ctx()), map[string]tftypes.Value{
		"id":                                tftypes.NewValue(tftypes.String, id),
		"default_group_delivery_preference": tftypes.NewValue(tftypes.String, preference),
	})
}

// notificationSettingsTestSettled expects the reads that confirm a write.
func notificationSettingsTestSettled(mock *azdosdkmocks.MockNotificationClient, p notificationapi.DefaultGroupDeliveryPreference) {
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference(p)}, nil).
		Times(notificationSettingsSettleReads)
}

func notificationSettingsTestUpdateArgs(p notificationapi.DefaultGroupDeliveryPreference) notificationapi.UpdateSettingsArgs {
	return notificationapi.UpdateSettingsArgs{UpdateParameters: &notificationapi.NotificationAdminSettingsUpdateParameters{
		DefaultGroupDeliveryPreference: notificationSettingsTestPreference(p),
	}}
}

func TestNotificationSettingsResource_Create_UsesWriteResponse(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	// State is built from the PATCH response, after the reads confirmed the write.
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery"),
		}, nil).Times(1)
	notificationSettingsTestSettled(mock, "noDelivery")

	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}}
	r.Create(notification07Ctx(), req, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, notificationSettingsID, got.ID.ValueString())
	assert.Equal(t, "noDelivery", got.DefaultGroupDeliveryPreference.ValueString())
}

func TestNotificationSettingsResource_Update_UsesWriteResponse(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("eachMember")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember"),
		}, nil).Times(1)
	notificationSettingsTestSettled(mock, "eachMember")

	req := resource.UpdateRequest{
		Plan:  tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "eachMember"), Schema: schemaResp.Schema},
		State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "noDelivery"), Schema: schemaResp.Schema},
	}
	resp := resource.UpdateResponse{State: tfsdk.State{Raw: req.State.Raw.Copy(), Schema: schemaResp.Schema}}
	r.Update(notification07Ctx(), req, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, "eachMember", got.DefaultGroupDeliveryPreference.ValueString())
}

func TestNotificationSettingsResource_Write_Errors(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(nil, notification07Boom()).Times(1)
	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}}
	r.Create(notification07Ctx(), req, &resp)
	assert.True(t, resp.Diagnostics.HasError())

	// A response without the preference is an error, not a guess.
	r2, mock2, schemaResp2 := notificationSettingsTestResource(t)
	mock2.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{}, nil).Times(1)
	req2 := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp2, nil, "noDelivery"), Schema: schemaResp2.Schema}}
	resp2 := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp2, nil, nil), Schema: schemaResp2.Schema}}
	r2.Create(notification07Ctx(), req2, &resp2)
	assert.True(t, resp2.Diagnostics.HasError())
}

// TestNotificationSettingsResource_Write_WaitsOutStaleReads covers the live behaviour: right after a
// write the service serves the old value, can serve the new one once, and flips back.
func TestNotificationSettingsResource_Write_WaitsOutStaleReads(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery"),
		}, nil).Times(1)
	read := func(p notificationapi.DefaultGroupDeliveryPreference) *gomock.Call {
		return mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
			Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference(p)}, nil)
	}
	gomock.InOrder(
		read("eachMember"), // stale
		read("noDelivery"), // fresh once
		read("eachMember"), // flips back
		read("noDelivery"),
		read("noDelivery"),
		read("noDelivery"), // three in a row: settled
	)

	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}}
	r.Create(notification07Ctx(), req, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotificationSettingsResource_Write_TimesOutWhenNeverSettled(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery"),
		}, nil).Times(1)
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember")}, nil).
		MinTimes(2)

	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}}
	r.Create(notification07Ctx(), req, &resp)
	require.True(t, resp.Diagnostics.HasError(), "a write the service never reflects is a clear error")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still reports")
}

func TestNotificationSettingsResource_Write_ReadErrorDuringSettleSurfaces(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("noDelivery")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery"),
		}, nil).Times(1)
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).Return(nil, notification07Boom()).Times(1)

	req := resource.CreateRequest{Plan: tfsdk.Plan{Raw: notificationSettingsTestRaw(t, schemaResp, nil, "noDelivery"), Schema: schemaResp.Schema}}
	resp := resource.CreateResponse{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, nil, nil), Schema: schemaResp.Schema}}
	r.Create(notification07Ctx(), req, &resp)
	require.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSettingsResource_Read(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("noDelivery"),
		}, nil).Times(1)

	raw := notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "eachMember")
	resp := resource.ReadResponse{State: tfsdk.State{Raw: raw.Copy(), Schema: schemaResp.Schema}}
	r.Read(notification07Ctx(), resource.ReadRequest{State: tfsdk.State{Raw: raw, Schema: schemaResp.Schema}}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, "noDelivery", got.DefaultGroupDeliveryPreference.ValueString(), "drift must be read back")
}

func TestNotificationSettingsResource_Read_Error(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).Return(nil, notification07Boom()).Times(1)
	raw := notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "eachMember")
	resp := resource.ReadResponse{State: tfsdk.State{Raw: raw.Copy(), Schema: schemaResp.Schema}}
	r.Read(notification07Ctx(), resource.ReadRequest{State: tfsdk.State{Raw: raw, Schema: schemaResp.Schema}}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSettingsResource_Delete_RestoresDefault(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("eachMember")).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember"),
		}, nil).Times(1)
	notificationSettingsTestSettled(mock, "eachMember")
	req := resource.DeleteRequest{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "noDelivery"), Schema: schemaResp.Schema}}
	var resp resource.DeleteResponse
	r.Delete(notification07Ctx(), req, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestNotificationSettingsResource_Delete_Error(t *testing.T) {
	r, mock, schemaResp := notificationSettingsTestResource(t)
	mock.EXPECT().UpdateSettings(gomock.Any(), notificationSettingsTestUpdateArgs("eachMember")).Return(nil, notification07Boom()).Times(1)
	req := resource.DeleteRequest{State: tfsdk.State{Raw: notificationSettingsTestRaw(t, schemaResp, notificationSettingsID, "noDelivery"), Schema: schemaResp.Schema}}
	var resp resource.DeleteResponse
	r.Delete(notification07Ctx(), req, &resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestNotificationSettingsResource_ImportState(t *testing.T) {
	r, _, schemaResp := notificationSettingsTestResource(t)
	empty := notificationSettingsTestRaw(t, schemaResp, nil, nil)
	resp := resource.ImportStateResponse{State: tfsdk.State{Raw: empty, Schema: schemaResp.Schema}}
	r.ImportState(notification07Ctx(), resource.ImportStateRequest{ID: notificationSettingsID}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	bad := resource.ImportStateResponse{State: tfsdk.State{Raw: empty, Schema: schemaResp.Schema}}
	r.ImportState(notification07Ctx(), resource.ImportStateRequest{ID: "other"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}

func TestNotificationSettingsResource_PreferenceValidator(t *testing.T) {
	_, _, schemaResp := notificationSettingsTestResource(t)
	validators := schemaResp.Schema.Attributes["default_group_delivery_preference"].(interface {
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
	assert.True(t, check("eachMember"))
	assert.True(t, check("noDelivery"))
	for _, bad := range []string{"", "everyone", "EachMember", "none"} {
		assert.False(t, check(bad), "%q must be rejected", bad)
	}
}

func TestNotificationSettingsDataSource_Read(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	d := &notificationSettingsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: notification07Ctx()}}
	var schemaResp datasource.SchemaResponse
	d.Schema(notification07Ctx(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Schema.ValidateImplementation(notification07Ctx()).HasError())
	objType := schemaResp.Schema.Type().TerraformType(notification07Ctx())

	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).
		Return(&notificationapi.NotificationAdminSettings{
			DefaultGroupDeliveryPreference: notificationSettingsTestPreference("eachMember"),
		}, nil).Times(1)
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}
	d.Read(notification07Ctx(), datasource.ReadRequest{Config: tfsdk.Config{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got notificationSettingsModel
	require.False(t, resp.State.Get(notification07Ctx(), &got).HasError())
	assert.Equal(t, "eachMember", got.DefaultGroupDeliveryPreference.ValueString())

	mock.EXPECT().GetSettings(gomock.Any(), notificationapi.GetSettingsArgs{}).Return(nil, notification07Boom()).Times(1)
	errResp := datasource.ReadResponse{State: tfsdk.State{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}
	d.Read(notification07Ctx(), datasource.ReadRequest{Config: tfsdk.Config{Raw: notification07Object(t, objType, nil), Schema: schemaResp.Schema}}, &errResp)
	assert.True(t, errResp.Diagnostics.HasError())
}
