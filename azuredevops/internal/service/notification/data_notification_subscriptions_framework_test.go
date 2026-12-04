//go:build all || data_notification_subscriptions

package notification

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

const (
	notificationSubscriptionsTestTarget  = "11111111-2222-3333-4444-555555555555"
	notificationSubscriptionsTestProject = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

func notificationSubscriptionsStr(s string) *string { return &s }

// notificationSubscriptionsFixture is a subscription that exercises every exposed attribute.
func notificationSubscriptionsFixture(id string) notificationapi.NotificationSubscription {
	project := uuid.MustParse(notificationSubscriptionsTestProject)
	status := notificationapi.SubscriptionStatusValues.PendingDeletion
	custom := true
	index := 1
	maxLevel := 0
	return notificationapi.NotificationSubscription{
		Id:            notificationSubscriptionsStr(id),
		Description:   notificationSubscriptionsStr("A work item changed"),
		StatusMessage: notificationSubscriptionsStr("about to go"),
		Status:        &status,
		Channel: &notificationapi.ISubscriptionChannel{
			Type:             notificationSubscriptionsStr("EmailHtml"),
			Address:          notificationSubscriptionsStr("someone@example.invalid"),
			UseCustomAddress: &custom,
		},
		Filter: &notificationapi.ISubscriptionFilter{
			Type:      notificationSubscriptionsStr("Expression"),
			EventType: notificationSubscriptionsStr("ms.vss-work.workitem-changed-event"),
			Criteria: &notificationapi.ExpressionFilterModel{
				Clauses: &[]notificationapi.ExpressionFilterClause{
					{FieldName: notificationSubscriptionsStr("Status"), Operator: notificationSubscriptionsStr("="), Value: notificationSubscriptionsStr("Failed"), Index: &index},
				},
				MaxGroupLevel: &maxLevel,
			},
		},
		Subscriber: &webapi.IdentityRef{Id: notificationSubscriptionsStr(notificationSubscriptionsTestTarget)},
		Scope:      &notificationapi.SubscriptionScope{Id: &project, Type: notificationSubscriptionsStr("project")},
	}
}

func TestNotificationSubscriptions_FlattenCoversEveryAttribute(t *testing.T) {
	got, err := notificationSubscriptionsFlatten(notificationSubscriptionsFixture("sub-1"))
	require.NoError(t, err)

	assert.Equal(t, "sub-1", got.ID.ValueString())
	assert.Equal(t, notificationSubscriptionsTestProject, got.ProjectID.ValueString())
	assert.Equal(t, "ms.vss-work.workitem-changed-event", got.SubscriptionType.ValueString())
	assert.Equal(t, notificationSubscriptionsTestTarget, got.SubscriberID.ValueString())
	assert.Equal(t, "EmailHtml", got.ChannelType.ValueString())
	assert.Equal(t, "someone@example.invalid", got.ChannelAddress.ValueString())
	assert.Equal(t, "Expression", got.FilterType.ValueString())
	assert.JSONEq(t, `{"clauses":[{"fieldName":"Status","index":1,"operator":"=","value":"Failed"}],"maxGroupLevel":0}`, got.FilterCriteria.ValueString())
	assert.Equal(t, "pendingDeletion", got.Status.ValueString())
	assert.Equal(t, "A work item changed", got.Description.ValueString())
	assert.Equal(t, "about to go", got.StatusMessage.ValueString())
}

func TestNotificationSubscriptions_FlattenSparseSubscriptionGivesKnownEmptyValues(t *testing.T) {
	got, err := notificationSubscriptionsFlatten(notificationapi.NotificationSubscription{Id: notificationSubscriptionsStr("bare")})
	require.NoError(t, err)

	for name, v := range map[string]types.String{
		"project_id": got.ProjectID, "subscription_type": got.SubscriptionType, "subscriber_id": got.SubscriberID,
		"channel_type": got.ChannelType, "channel_address": got.ChannelAddress, "filter_type": got.FilterType,
		"filter_criteria": got.FilterCriteria, "status": got.Status, "description": got.Description,
		"status_message": got.StatusMessage,
	} {
		assert.False(t, v.IsNull() || v.IsUnknown(), "%s must be a known value so the data source never stores an unknown", name)
		assert.Equal(t, "", v.ValueString(), name)
	}
}

func TestNotificationSubscriptions_ExpandListArgs(t *testing.T) {
	ids, diags := types.SetValueFrom(context.Background(), types.StringType, []string{"b", "a"})
	require.False(t, diags.HasError())

	args, err := notificationSubscriptionsListArgs(notificationSubscriptionsModel{
		TargetID:   types.StringValue(notificationSubscriptionsTestTarget),
		IDs:        ids,
		QueryFlags: types.StringValue("includeFilterDetails,includeInvalidSubscriptions"),
	})
	require.NoError(t, err)

	require.NotNil(t, args.TargetId)
	assert.Equal(t, notificationSubscriptionsTestTarget, args.TargetId.String())
	require.NotNil(t, args.Ids)
	assert.Equal(t, []string{"a", "b"}, *args.Ids, "ids are sent sorted so the request is stable")
	require.NotNil(t, args.QueryFlags)
	assert.Equal(t, notificationapi.SubscriptionQueryFlags("includeFilterDetails,includeInvalidSubscriptions"), *args.QueryFlags)
}

func TestNotificationSubscriptions_ExpandListArgsEmptyModelSendsNothing(t *testing.T) {
	args, err := notificationSubscriptionsListArgs(notificationSubscriptionsModel{
		TargetID: types.StringNull(), IDs: types.SetNull(types.StringType), QueryFlags: types.StringNull(),
	})
	require.NoError(t, err)
	assert.Nil(t, args.TargetId)
	assert.Nil(t, args.Ids)
	assert.Nil(t, args.QueryFlags)
}

func TestNotificationSubscriptions_ExpandListArgsRejectsBadTarget(t *testing.T) {
	_, err := notificationSubscriptionsListArgs(notificationSubscriptionsModel{
		TargetID: types.StringValue("not-a-uuid"), IDs: types.SetNull(types.StringType), QueryFlags: types.StringNull(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "target_id")
}

func TestNotificationSubscriptions_ExpandQueryCarriesEveryConditionField(t *testing.T) {
	query, err := notificationSubscriptionsQuery(notificationSubscriptionsModel{
		QueryFlags: types.StringValue("includeFilterDetails"),
		Condition: []notificationSubscriptionsConditionModel{
			{
				FilterEventType: types.StringValue("ms.vss-work.workitem-changed-event"),
				FilterType:      types.StringValue("Expression"),
				Flags:           types.StringValue("groupSubscription"),
				Scope:           types.StringValue(notificationSubscriptionsTestProject),
				SubscriberID:    types.StringValue(notificationSubscriptionsTestTarget),
				SubscriptionID:  types.StringValue("sub-9"),
			},
			{
				FilterEventType: types.StringValue("ms.vss-build.build-completed-event"),
				FilterType:      types.StringNull(), Flags: types.StringNull(), Scope: types.StringNull(),
				SubscriberID: types.StringNull(), SubscriptionID: types.StringNull(),
			},
		},
	})
	require.NoError(t, err)

	require.NotNil(t, query.QueryFlags)
	assert.Equal(t, notificationapi.SubscriptionQueryFlags("includeFilterDetails"), *query.QueryFlags)
	require.NotNil(t, query.Conditions)
	require.Len(t, *query.Conditions, 2)

	full := (*query.Conditions)[0]
	require.NotNil(t, full.Filter)
	assert.Equal(t, "ms.vss-work.workitem-changed-event", *full.Filter.EventType)
	assert.Equal(t, "Expression", *full.Filter.Type)
	assert.Equal(t, notificationapi.SubscriptionFlags("groupSubscription"), *full.Flags)
	assert.Equal(t, notificationSubscriptionsTestProject, *full.Scope)
	assert.Equal(t, notificationSubscriptionsTestTarget, full.SubscriberId.String())
	assert.Equal(t, "sub-9", *full.SubscriptionId)

	sparse := (*query.Conditions)[1]
	require.NotNil(t, sparse.Filter)
	assert.Equal(t, "ms.vss-build.build-completed-event", *sparse.Filter.EventType)
	assert.Equal(t, "Expression", *sparse.Filter.Type, "an event type without a filter_type is sent with the default filter type: the service refuses it without one")
	assert.Nil(t, sparse.Flags)
	assert.Nil(t, sparse.Scope)
	assert.Nil(t, sparse.SubscriberId)
	assert.Nil(t, sparse.SubscriptionId)
}

func TestNotificationSubscriptions_ExpandQueryRejectsBadSubscriber(t *testing.T) {
	_, err := notificationSubscriptionsQuery(notificationSubscriptionsModel{
		Condition: []notificationSubscriptionsConditionModel{{
			SubscriberID: types.StringValue("nope"), FilterEventType: types.StringNull(), FilterType: types.StringNull(),
			Flags: types.StringNull(), Scope: types.StringNull(), SubscriptionID: types.StringNull(),
		}},
		QueryFlags: types.StringNull(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "condition[0].subscriber_id")
}

func TestNotificationSubscriptions_FlagValidators(t *testing.T) {
	cases := []struct {
		name  string
		build func() validator.String
		value string
		valid bool
	}{
		{"query_flags single", notificationSubscriptionsQueryFlagsValidator, "includeFilterDetails", true},
		{"query_flags combined", notificationSubscriptionsQueryFlagsValidator, "includeFilterDetails, includeInvalidSubscriptions", true},
		{"query_flags none", notificationSubscriptionsQueryFlagsValidator, "none", true},
		{"query_flags unknown", notificationSubscriptionsQueryFlagsValidator, "includeEverything", false},
		{"query_flags empty member", notificationSubscriptionsQueryFlagsValidator, "includeFilterDetails,", false},
		{"condition flags single", notificationSubscriptionsFlagsValidator, "groupSubscription", true},
		{"condition flags combined", notificationSubscriptionsFlagsValidator, "teamSubscription,canOptOut", true},
		{"condition flags unknown", notificationSubscriptionsFlagsValidator, "everyone", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			tc.build().ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(tc.value)}, resp)
			assert.Equal(t, !tc.valid, resp.Diagnostics.HasError(), "value %q", tc.value)
		})
	}
}

func TestNotificationSubscriptions_FlagValidatorsIgnoreNullAndUnknown(t *testing.T) {
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		notificationSubscriptionsQueryFlagsValidator().ValidateString(context.Background(), validator.StringRequest{ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}

func TestNotificationSubscriptions_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewNotificationSubscriptionsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_notification_subscriptions", resp.TypeName)
}

// notificationSubscriptionsRawConfig builds the config value of the data source from attribute values.
func notificationSubscriptionsRawConfig(t *testing.T, ds datasource.DataSource, values map[string]tftypes.Value) (tftypes.Value, datasource.SchemaResponse) {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema must be valid: %v", schemaResp.Diagnostics)
	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	all := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		all[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		all[name] = v
	}
	return tftypes.NewValue(objType, all), schemaResp
}

func notificationSubscriptionsRead(t *testing.T, ds datasource.DataSource, raw tftypes.Value, schemaResp datasource.SchemaResponse) datasource.ReadResponse {
	t.Helper()
	req := datasource.ReadRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}
	resp := datasource.ReadResponse{State: tfsdk.State{Raw: tftypes.NewValue(raw.Type(), nil), Schema: schemaResp.Schema}}
	ds.Read(context.Background(), req, &resp)
	return resp
}

func notificationSubscriptionsIDsValue(t *testing.T, ds datasource.DataSource, ids ...string) tftypes.Value {
	t.Helper()
	raw, _ := notificationSubscriptionsRawConfig(t, ds, nil)
	objType := raw.Type().(tftypes.Object)
	elems := make([]tftypes.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, tftypes.NewValue(tftypes.String, id))
	}
	return tftypes.NewValue(objType.AttributeTypes["ids"], elems)
}

func TestNotificationSubscriptions_ReadWithoutConditionsListsAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ctx := context.Background()
	ds := &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: ctx}}

	ids := []string{"sub-b", "sub-a"}
	wantIDs := []string{"sub-a", "sub-b"}
	flags := notificationapi.SubscriptionQueryFlags("includeFilterDetails")
	target := uuid.MustParse(notificationSubscriptionsTestTarget)
	// The service answers in an arbitrary order; the data source sorts by id.
	mock.EXPECT().
		ListSubscriptions(gomock.Any(), notificationapi.ListSubscriptionsArgs{TargetId: &target, Ids: &wantIDs, QueryFlags: &flags}).
		Return(&[]notificationapi.NotificationSubscription{notificationSubscriptionsFixture("sub-b"), notificationSubscriptionsFixture("sub-a")}, nil).
		Times(1)

	_, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	raw, _ := notificationSubscriptionsRawConfig(t, ds, map[string]tftypes.Value{
		"target_id":   tftypes.NewValue(tftypes.String, notificationSubscriptionsTestTarget),
		"query_flags": tftypes.NewValue(tftypes.String, "includeFilterDetails"),
		"ids":         notificationSubscriptionsIDsValue(t, ds, ids...),
	})

	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state notificationSubscriptionsModel
	require.False(t, resp.State.Get(ctx, &state).HasError())
	require.Len(t, state.Subscriptions, 2)
	assert.Equal(t, "sub-a", state.Subscriptions[0].ID.ValueString())
	assert.Equal(t, "sub-b", state.Subscriptions[1].ID.ValueString())
	assert.Equal(t, "EmailHtml", state.Subscriptions[0].ChannelType.ValueString())
	assert.False(t, state.ID.IsNull() || state.ID.IsUnknown() || state.ID.ValueString() == "")
}

func TestNotificationSubscriptions_ReadWithConditionsQueries(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ctx := context.Background()
	ds := &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: ctx}}

	var sent *notificationapi.SubscriptionQuery
	mock.EXPECT().
		QuerySubscriptions(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args notificationapi.QuerySubscriptionsArgs) (*[]notificationapi.NotificationSubscription, error) {
			sent = args.SubscriptionQuery
			return &[]notificationapi.NotificationSubscription{notificationSubscriptionsFixture("sub-q")}, nil
		}).
		Times(1)

	raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	objType := raw.Type().(tftypes.Object)
	condType := objType.AttributeTypes["condition"].(tftypes.List).ElementType.(tftypes.Object)
	cond := map[string]tftypes.Value{}
	for name, typ := range condType.AttributeTypes {
		cond[name] = tftypes.NewValue(typ, nil)
	}
	cond["filter_event_type"] = tftypes.NewValue(tftypes.String, "ms.vss-work.workitem-changed-event")
	cond["scope"] = tftypes.NewValue(tftypes.String, notificationSubscriptionsTestProject)
	raw, _ = notificationSubscriptionsRawConfig(t, ds, map[string]tftypes.Value{
		"condition": tftypes.NewValue(objType.AttributeTypes["condition"], []tftypes.Value{tftypes.NewValue(condType, cond)}),
	})

	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	require.Len(t, *sent.Conditions, 1)
	assert.Equal(t, "ms.vss-work.workitem-changed-event", *(*sent.Conditions)[0].Filter.EventType)
	assert.Equal(t, notificationSubscriptionsTestProject, *(*sent.Conditions)[0].Scope)

	var state notificationSubscriptionsModel
	require.False(t, resp.State.Get(ctx, &state).HasError())
	require.Len(t, state.Subscriptions, 1)
	assert.Equal(t, "sub-q", state.Subscriptions[0].ID.ValueString())
}

func TestNotificationSubscriptions_ReadEmptyResultIsAnEmptyListNotNull(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ctx := context.Background()
	ds := &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: ctx}}
	mock.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(&[]notificationapi.NotificationSubscription{}, nil).Times(1)

	raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var subs types.List
	require.False(t, resp.State.GetAttribute(ctx, path.Root("subscriptions"), &subs).HasError())
	assert.False(t, subs.IsNull(), "an empty result is an empty list, never null")
	assert.Len(t, subs.Elements(), 0)
}

func TestNotificationSubscriptions_ReadSurfacesAPIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ds := &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
	mock.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)

	raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestNotificationSubscriptions_ReadSurfacesQueryAPIError(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ds := &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
	mock.EXPECT().QuerySubscriptions(gomock.Any(), gomock.Any()).Return(nil, errors.New("query boom")).Times(1)

	raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	objType := raw.Type().(tftypes.Object)
	condType := objType.AttributeTypes["condition"].(tftypes.List).ElementType.(tftypes.Object)
	cond := map[string]tftypes.Value{}
	for name, typ := range condType.AttributeTypes {
		cond[name] = tftypes.NewValue(typ, nil)
	}
	raw, _ = notificationSubscriptionsRawConfig(t, ds, map[string]tftypes.Value{
		"condition": tftypes.NewValue(objType.AttributeTypes["condition"], []tftypes.Value{tftypes.NewValue(condType, cond)}),
	})
	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "query boom")
}

func TestNotificationSubscriptions_ReadFailsWithoutClientOrBody(t *testing.T) {
	ds := &notificationSubscriptionsDataSource{}
	raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, nil)
	resp := notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.True(t, resp.Diagnostics.HasError(), "an unconfigured provider is an error, not a silent empty result")

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mock := azdosdkmocks.NewMockNotificationClient(ctrl)
	ds = &notificationSubscriptionsDataSource{client: &client.AggregatedClient{NotificationClient: mock, Ctx: context.Background()}}
	mock.EXPECT().ListSubscriptions(gomock.Any(), gomock.Any()).Return(nil, nil).Times(1)
	resp = notificationSubscriptionsRead(t, ds, raw, schemaResp)
	require.True(t, resp.Diagnostics.HasError(), "a nil body is an error")
}

func TestNotificationSubscriptions_IDIsStableForSameInputsAndDiffersForOthers(t *testing.T) {
	a := notificationSubscriptionsQueryID(notificationSubscriptionsModel{TargetID: types.StringValue(notificationSubscriptionsTestTarget), IDs: types.SetNull(types.StringType), QueryFlags: types.StringNull()})
	b := notificationSubscriptionsQueryID(notificationSubscriptionsModel{TargetID: types.StringValue(notificationSubscriptionsTestTarget), IDs: types.SetNull(types.StringType), QueryFlags: types.StringNull()})
	c := notificationSubscriptionsQueryID(notificationSubscriptionsModel{TargetID: types.StringNull(), IDs: types.SetNull(types.StringType), QueryFlags: types.StringValue("includeFilterDetails")})
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, c)
}

func TestNotificationSubscriptions_ValidateConfigRejectsConditionWithListInputs(t *testing.T) {
	ds := &notificationSubscriptionsDataSource{}
	ctx := context.Background()

	build := func(extra map[string]tftypes.Value, withCondition bool) datasource.ValidateConfigResponse {
		raw, schemaResp := notificationSubscriptionsRawConfig(t, ds, extra)
		objType := raw.Type().(tftypes.Object)
		condType := objType.AttributeTypes["condition"].(tftypes.List).ElementType.(tftypes.Object)
		conditions := []tftypes.Value{}
		if withCondition {
			cond := map[string]tftypes.Value{}
			for name, typ := range condType.AttributeTypes {
				cond[name] = tftypes.NewValue(typ, nil)
			}
			conditions = append(conditions, tftypes.NewValue(condType, cond))
		}
		values := map[string]tftypes.Value{"condition": tftypes.NewValue(objType.AttributeTypes["condition"], conditions)}
		for k, v := range extra {
			values[k] = v
		}
		raw, _ = notificationSubscriptionsRawConfig(t, ds, values)
		var resp datasource.ValidateConfigResponse
		ds.ValidateConfig(ctx, datasource.ValidateConfigRequest{Config: tfsdk.Config{Raw: raw, Schema: schemaResp.Schema}}, &resp)
		return resp
	}

	target := map[string]tftypes.Value{"target_id": tftypes.NewValue(tftypes.String, notificationSubscriptionsTestTarget)}
	assert.True(t, build(target, true).Diagnostics.HasError(), "condition with target_id is rejected")
	assert.False(t, build(target, false).Diagnostics.HasError(), "target_id alone is accepted (an absent block is an empty list)")
	assert.False(t, build(nil, true).Diagnostics.HasError(), "condition alone is accepted")
	assert.False(t, build(nil, false).Diagnostics.HasError(), "no input at all is accepted")
}

func TestNotificationSubscriptions_ExpandQueryFilterTypeAloneIsSentWithoutEventType(t *testing.T) {
	query, err := notificationSubscriptionsQuery(notificationSubscriptionsModel{
		QueryFlags: types.StringNull(),
		Condition: []notificationSubscriptionsConditionModel{{
			FilterType: types.StringValue("Actor"), FilterEventType: types.StringNull(), Flags: types.StringNull(),
			Scope: types.StringNull(), SubscriberID: types.StringNull(), SubscriptionID: types.StringNull(),
		}},
	})
	require.NoError(t, err)
	filter := (*query.Conditions)[0].Filter
	require.NotNil(t, filter)
	assert.Equal(t, "Actor", *filter.Type)
	assert.Nil(t, filter.EventType)
}

func TestNotificationSubscriptions_ExpandQueryWithoutFilterFieldsSendsNoFilter(t *testing.T) {
	query, err := notificationSubscriptionsQuery(notificationSubscriptionsModel{
		QueryFlags: types.StringNull(),
		Condition: []notificationSubscriptionsConditionModel{{
			SubscriptionID: types.StringValue("sub-1"), FilterType: types.StringNull(), FilterEventType: types.StringNull(),
			Flags: types.StringNull(), Scope: types.StringNull(), SubscriberID: types.StringNull(),
		}},
	})
	require.NoError(t, err)
	assert.Nil(t, (*query.Conditions)[0].Filter)
}
