//go:build all || (data_notification_subscription && resource_notification_subscription)

package notification

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// notifSubDataTestRead drives the data source Read for the subscription id with the given query
// flags configured (nil leaves them unset) and returns the resulting model.
func notifSubDataTestRead(t *testing.T, mock *azdosdkmocks.MockNotificationClient, id string, flags []string) (notificationSubscriptionDataModel, datasource.ReadResponse) {
	t.Helper()
	ctx := context.Background()
	ds := &notificationSubscriptionDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: ctx}}
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

	raw := notificationDataSourceConfigRaw(id)
	if flags != nil {
		values := make([]tftypes.Value, 0, len(flags))
		for _, f := range flags {
			values = append(values, tftypes.NewValue(tftypes.String, f))
		}
		fields := map[string]tftypes.Value{}
		require.NoError(t, raw.As(&fields))
		fields["query_flags"] = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, values)
		raw = tftypes.NewValue(raw.Type(), fields)
	}
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: raw.Copy(), Schema: schemaResp.Schema}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}, &resp)
	var model notificationSubscriptionDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(ctx, &model).HasError())
	}
	return model, resp
}

func TestNotifSubData_QueryFlagsAreSentToTheService(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	id := "321"
	want := notificationapi.SubscriptionQueryFlags("alwaysReturnBasicInformation,includeFilterDetails")
	mock.EXPECT().GetSubscription(gomock.Any(), notificationapi.GetSubscriptionArgs{SubscriptionId: &id, QueryFlags: &want}).
		Return(notifSubTestAPISubscription(id), nil).Times(1)

	model, resp := notifSubDataTestRead(t, mock, id, []string{"includeFilterDetails", "alwaysReturnBasicInformation"})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, id, model.ID.ValueString())
	assert.Len(t, model.QueryFlags.Elements(), 2, "the configured flags stay in state")
}

func TestNotifSubData_NoQueryFlagsSendsNone(t *testing.T) {
	assert.Nil(t, notifSubQueryFlags(types.SetNull(types.StringType)))
	assert.Nil(t, notifSubQueryFlags(types.SetValueMust(types.StringType, []attr.Value{})))
	flags := notifSubQueryFlags(types.SetValueMust(types.StringType, []attr.Value{types.StringValue("includeFilterDetails")}))
	require.NotNil(t, flags)
	assert.Equal(t, "includeFilterDetails", string(*flags))
}

func TestNotifSubData_QueryFlagsValidator(t *testing.T) {
	ctx := context.Background()
	var resp datasource.SchemaResponse
	NewNotificationSubscriptionDataSource().Schema(ctx, datasource.SchemaRequest{}, &resp)
	attribute := resp.Schema.Attributes["query_flags"]
	require.NotNil(t, attribute)
	assert.True(t, attribute.IsOptional())
	assert.False(t, attribute.IsComputed())
}

func TestNotifSubData_NotFoundIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	id := "404"
	mock.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notifSubTestNotFound()).Times(1)
	_, resp := notifSubDataTestRead(t, mock, id, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), id)
}

func TestNotifSubData_ServiceErrorIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	mock.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, context.DeadlineExceeded).Times(1)
	_, resp := notifSubDataTestRead(t, mock, "1", nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading notification subscription", resp.Diagnostics.Errors()[0].Summary())
}

func TestNotifSubData_NilClientIsAnError(t *testing.T) {
	ctx := context.Background()
	ds := &notificationSubscriptionDataSource{}
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	raw := notificationDataSourceConfigRaw("1")
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: raw.Copy(), Schema: schemaResp.Schema}}
	ds.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}, &resp)
	assert.True(t, resp.Diagnostics.HasError(), "an unconfigured provider must fail the read, not skip it")
}

func TestNotifSubData_ChannelAddressAndCriteriaComeFromTheService(t *testing.T) {
	sub := notifSubTestAPISubscription("7")
	address := "someone@example.com"
	sub.Channel.Address = &address
	field, op, value, logical := "System.WorkItemType", "=", "Bug", ""
	index := 1
	level := 0
	sub.Filter.Criteria = &notificationapi.ExpressionFilterModel{
		Clauses:       &[]notificationapi.ExpressionFilterClause{{FieldName: &field, Operator: &op, Value: &value, LogicalOperator: &logical, Index: &index}},
		Groups:        &[]notificationapi.ExpressionFilterGroup{},
		MaxGroupLevel: &level,
	}
	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(sub, &model)
	assert.Equal(t, address, model.ChannelAddress.ValueString())
	assert.Equal(t, `{"clauses":[{"logicalOperator":"","fieldName":"System.WorkItemType","operator":"=","value":"Bug","index":1}],"groups":[],"maxGroupLevel":0}`,
		model.FilterCriteria.ValueString())
	require.Len(t, model.FilterClause.Elements(), 1)
	assert.Equal(t, types.StringValue("Bug"), model.FilterClause.Elements()[0].(types.Object).Attributes()["value"])
	assert.Equal(t, types.Int64Value(0), model.FilterMaxGroupLevel)
	assert.True(t, model.FilterInclusions.IsNull())
	assert.True(t, model.FilterArtifactID.IsNull())
}

func TestNotifSubData_ActorArtifactAndIdentityFields(t *testing.T) {
	sub := notifSubTestAPISubscription("8")
	actor := "Actor"
	sub.Filter.Type = &actor
	sub.Filter.Inclusions = &[]string{"Assigned To"}
	sub.Filter.Exclusions = &[]string{}
	deleted, optedOut := false, true
	sub.Subscriber.IsDeletedInOrigin = &deleted
	sub.UserSettings = &notificationapi.SubscriptionUserSettings{OptedOut: &optedOut}
	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(sub, &model)
	assert.Equal(t, notifSubFilterTestStringSet("Assigned To"), model.FilterInclusions)
	assert.Equal(t, types.BoolValue(false), model.SubscriberIsDeletedInOrigin)
	assert.Equal(t, types.BoolValue(true), model.UserSettings.Attributes()["opted_out"])

	follow := notifSubTestAPISubscription("9")
	artifact, empty, id, kind, uri := "Artifact", "", "452", "WorkItem", "vstfs:///WorkItemTracking/WorkItem/452"
	follow.Filter = &notificationapi.ISubscriptionFilter{Type: &artifact, EventType: &empty, ArtifactId: &id, ArtifactType: &kind, ArtifactUri: &uri}
	var followModel notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(follow, &followModel)
	assert.Equal(t, id, followModel.FilterArtifactID.ValueString())
	assert.Equal(t, kind, followModel.FilterArtifactType.ValueString())
	assert.Equal(t, uri, followModel.FilterArtifactURI.ValueString())
	assert.True(t, followModel.UserSettings.IsNull())
}
