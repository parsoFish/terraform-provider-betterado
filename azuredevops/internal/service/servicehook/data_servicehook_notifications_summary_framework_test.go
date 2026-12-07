//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const notifOtherSubscriptionID = "9b8a7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d"

func notifSummaryOf(id string, counts map[servicehooks.NotificationResult]int) servicehooks.NotificationSummary {
	subID := mustUUID(id)
	results := []servicehooks.NotificationResultsSummaryDetail{}
	for result, count := range counts {
		r, c := result, count
		results = append(results, servicehooks.NotificationResultsSummaryDetail{Result: &r, NotificationCount: &c})
	}
	return servicehooks.NotificationSummary{SubscriptionId: &subID, Results: &results}
}

func TestUnitServicehookNotificationsSummaryDataSource_Schema(t *testing.T) {
	d := NewServicehookNotificationsSummaryDataSource()
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())
	assert.False(t, sch.Schema.ValidateImplementation(context.Background()).HasError())

	for _, name := range []string{"subscription_ids", "publisher_id", "status", "result_type", "min_created_date", "max_created_date", "max_results", "max_results_per_subscription", "include_details"} {
		assert.True(t, sch.Schema.Attributes[name].IsOptional() && !sch.Schema.Attributes[name].IsComputed(), name)
	}
	for _, name := range []string{"id", "summary", "notifications"} {
		assert.True(t, sch.Schema.Attributes[name].IsComputed() && !sch.Schema.Attributes[name].IsOptional(), name)
	}
	for name, a := range sch.Schema.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_notifications_summary", meta.TypeName)
}

func TestUnitServicehookNotificationsSummaryDataSource_TimestampValidator(t *testing.T) {
	cases := map[string]bool{
		"2026-12-04T10:30:00Z":      true,
		"2026-12-04T10:30:00+01:00": true,
		"2026-12-04":                false,
		"yesterday":                 false,
		"":                          false,
	}
	for value, want := range cases {
		var resp validator.StringResponse
		rfc3339Validator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("min_created_date"), ConfigValue: types.StringValue(value)}, &resp)
		assert.Equal(t, want, !resp.Diagnostics.HasError(), "%q", value)
	}
	var resp validator.StringResponse
	rfc3339Validator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringNull()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "an unset value is not validated")
}

func TestUnitServicehookNotificationsSummaryDataSource_Read_BuildsTheQueryAndFlattensBothParts(t *testing.T) {
	f := newNotificationFixture(t)
	ids, diags := types.SetValueFrom(context.Background(), types.StringType, []string{notifOtherSubscriptionID, notifSubscriptionID})
	require.False(t, diags.HasError())

	query := func(_ context.Context, args servicehooks.QueryNotificationsArgs) (*servicehooks.NotificationsQuery, error) {
		q := args.Query
		require.NotNil(t, q)
		require.NotNil(t, q.SubscriptionIds)
		got := []string{(*q.SubscriptionIds)[0].String(), (*q.SubscriptionIds)[1].String()}
		assert.Equal(t, []string{notifSubscriptionID, notifOtherSubscriptionID}, got, "ids are sorted so the request is stable")
		assert.Equal(t, "tfs", *q.PublisherId)
		assert.Equal(t, servicehooks.NotificationStatusValues.Completed, *q.Status)
		assert.Equal(t, servicehooks.NotificationResultValues.Failed, *q.ResultType)
		assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), q.MinCreatedDate.Time)
		assert.Equal(t, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC), q.MaxCreatedDate.Time)
		assert.Equal(t, 50, *q.MaxResults)
		assert.Equal(t, 5, *q.MaxResultsPerSubscription)
		assert.True(t, *q.IncludeDetails)
		n := apiNotificationWithDetails(4)
		return &servicehooks.NotificationsQuery{
			Results: &[]servicehooks.Notification{n},
			Summary: &[]servicehooks.NotificationSummary{notifSummaryOf(notifSubscriptionID, map[servicehooks.NotificationResult]int{servicehooks.NotificationResultValues.Failed: 2})},
		}, nil
	}
	// publisher_id tfs: only the organisation host is asked.
	f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).DoAndReturn(query)

	resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, map[string]attr.Value{
		"subscription_ids": ids, "publisher_id": types.StringValue("tfs"),
		"status": types.StringValue("completed"), "result_type": types.StringValue("failed"),
		"min_created_date": types.StringValue("2026-12-01T00:00:00Z"), "max_created_date": types.StringValue("2026-12-05T00:00:00Z"),
		"max_results": types.Int64Value(50), "max_results_per_subscription": types.Int64Value(5),
		"include_details": types.BoolValue(true),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var summary []notificationSubscriptionSummaryModel
	notificationStateValue(t, resp, path.Root("summary"), &summary)
	require.Len(t, summary, 1)
	assert.Equal(t, notifSubscriptionID, summary[0].SubscriptionID.ValueString())
	require.Len(t, summary[0].Results, 1)
	assert.Equal(t, "failed", summary[0].Results[0].Result.ValueString())
	assert.EqualValues(t, 2, summary[0].Results[0].NotificationCount.ValueInt64())

	var notifications []notificationModel
	notificationStateValue(t, resp, path.Root("notifications"), &notifications)
	require.Len(t, notifications, 1)
	assert.EqualValues(t, 4, notifications[0].NotificationID.ValueInt64())
	require.NotNil(t, notifications[0].Details)
}

func TestUnitServicehookNotificationsSummaryDataSource_Read_HostSelection(t *testing.T) {
	answer := func(id string) *servicehooks.NotificationsQuery {
		return &servicehooks.NotificationsQuery{Summary: &[]servicehooks.NotificationSummary{
			notifSummaryOf(id, map[servicehooks.NotificationResult]int{servicehooks.NotificationResultValues.Succeeded: 1}),
		}}
	}
	summaryIDs := func(t *testing.T, resp *datasource.ReadResponse) []string {
		var summary []notificationSubscriptionSummaryModel
		notificationStateValue(t, resp, path.Root("summary"), &summary)
		ids := []string{}
		for _, s := range summary {
			ids = append(ids, s.SubscriptionID.ValueString())
		}
		return ids
	}

	t.Run("no publisher asks both hosts and combines the answers", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(answer(notifSubscriptionID), nil)
		f.release.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(answer(notifOtherSubscriptionID), nil)
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, []string{notifSubscriptionID, notifOtherSubscriptionID}, summaryIDs(t, resp))
		var results []notificationModel
		notificationStateValue(t, resp, path.Root("notifications"), &results)
		assert.NotNil(t, results, "no notifications is an empty list, not null")
	})

	t.Run("a subscription both hosts answer for is listed once, with the larger count", func(t *testing.T) {
		f := newNotificationFixture(t)
		succeeded := servicehooks.NotificationResultValues.Succeeded
		one := map[servicehooks.NotificationResult]int{succeeded: 1}
		two := map[servicehooks.NotificationResult]int{succeeded: 2}
		orgNotification := apiNotification(1, succeeded)
		releaseNotification := apiNotification(1, succeeded)
		secondNotification := apiNotification(2, succeeded)
		f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(&servicehooks.NotificationsQuery{
			Summary: &[]servicehooks.NotificationSummary{notifSummaryOf(notifSubscriptionID, one)},
			Results: &[]servicehooks.Notification{orgNotification},
		}, nil)
		f.release.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(&servicehooks.NotificationsQuery{
			Summary: &[]servicehooks.NotificationSummary{notifSummaryOf(notifSubscriptionID, two)},
			Results: &[]servicehooks.Notification{releaseNotification, secondNotification},
		}, nil)
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var summary []notificationSubscriptionSummaryModel
		notificationStateValue(t, resp, path.Root("summary"), &summary)
		require.Len(t, summary, 1)
		require.Len(t, summary[0].Results, 1)
		assert.EqualValues(t, 2, summary[0].Results[0].NotificationCount.ValueInt64())

		var notifications []notificationModel
		notificationStateValue(t, resp, path.Root("notifications"), &notifications)
		require.Len(t, notifications, 2, "notification 1 came from both hosts")
		assert.EqualValues(t, 1, notifications[0].NotificationID.ValueInt64())
		assert.EqualValues(t, 2, notifications[1].NotificationID.ValueInt64())
	})

	t.Run("a release publisher asks the release host only", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.release.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(answer(notifOtherSubscriptionID), nil)
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, map[string]attr.Value{"publisher_id": types.StringValue("rm")})
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, []string{notifOtherSubscriptionID}, summaryIDs(t, resp))
	})

	t.Run("an error names the host and is returned", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(answer(notifSubscriptionID), nil)
		f.release.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "release host")
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503 unavailable")
	})

	t.Run("an empty answer is an empty summary", func(t *testing.T) {
		f := newNotificationFixture(t)
		f.org.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(&servicehooks.NotificationsQuery{}, nil)
		f.release.EXPECT().QueryNotifications(gomock.Any(), gomock.Any()).Return(nil, nil)
		resp := notificationRead(t, &servicehookNotificationsSummaryDataSource{client: f.c}, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Empty(t, summaryIDs(t, resp))
	})

	t.Run("without a client", func(t *testing.T) {
		resp := notificationRead(t, NewServicehookNotificationsSummaryDataSource(), nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
	})
}

func TestUnitServicehookNotificationsSummaryDataSource_QueryIDIsStable(t *testing.T) {
	a := notificationsQueryID(servicehooks.NotificationsQuery{})
	assert.Equal(t, a, notificationsQueryID(servicehooks.NotificationsQuery{}))
	status := servicehooks.NotificationStatusValues.Queued
	assert.NotEqual(t, a, notificationsQueryID(servicehooks.NotificationsQuery{Status: &status}))
}

func mustUUID(s string) uuid.UUID { return uuid.MustParse(s) }
