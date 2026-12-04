//go:build all || resource_servicehook_webhook_tfs

package servicehook

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	tfsTestTeamID       = "66666666-6666-6666-6666-666666666666"
	tfsTestSubscriberID = "77777777-7777-7777-7777-777777777777"
	tfsTestTfsSubID     = "88888888-8888-8888-8888-888888888888"
)

var (
	tfsTestModified = time.Date(2026, 12, 5, 8, 1, 2, 0, time.UTC)
	tfsTestRetried  = time.Date(2026, 12, 6, 9, 3, 4, 0, time.UTC)
)

// tfsTestSubscriptionWithServerFields is tfsTestSubscription plus every
// server-computed field the service can add.
func tfsTestSubscriptionWithServerFields(eventType string, status servicehooks.SubscriptionStatus, publisher map[string]string) *servicehooks.Subscription {
	pi := map[string]string{"tfsSubscriptionId": tfsTestTfsSubID}
	for k, v := range publisher {
		pi[k] = v
	}
	sub := tfsTestSubscription(eventType, pi, nil)
	retries := byte(3)
	sub.Status = &status
	sub.ModifiedDate = &azuredevops.Time{Time: tfsTestModified}
	sub.LastProbationRetryDate = &azuredevops.Time{Time: tfsTestRetried}
	sub.ProbationRetries = &retries
	sub.ModifiedBy = &webapi.IdentityRef{
		Id:          converter.String("99999999-9999-9999-9999-999999999999"),
		DisplayName: converter.String("Test Modifier"),
		UniqueName:  converter.String("modifier@example.invalid"),
	}
	sub.Subscriber = &webapi.IdentityRef{
		Id:          converter.String("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"),
		DisplayName: converter.String("Test Subscriber"),
		UniqueName:  converter.String("subscriber@example.invalid"),
	}
	return sub
}

func tfsObjectString(t *testing.T, obj types.Object, key string) string {
	t.Helper()
	require.False(t, obj.IsNull(), "identity object is null")
	v, ok := obj.Attributes()[key].(types.String)
	require.True(t, ok, "identity attribute %q is not a string", key)
	return v.ValueString()
}

func TestServicehookWebhookTfs_Schema_ServerFields(t *testing.T) {
	s := tfsTestSchema(t)

	status, ok := s.Attributes["status"].(schema.StringAttribute)
	require.True(t, ok, "status is a string attribute")
	assert.True(t, status.Optional)
	assert.True(t, status.Computed, "a system-disabled subscription is visible in state")

	for _, name := range []string{"team_id", "subscriber_id"} {
		a, ok := s.Attributes[name].(schema.StringAttribute)
		require.True(t, ok, "%s is a string attribute", name)
		assert.True(t, a.Optional, name)
		assert.False(t, a.Computed, name)
	}

	for _, name := range []string{"last_probation_retry_date", "modified_date", "tfs_subscription_id"} {
		a, ok := s.Attributes[name].(schema.StringAttribute)
		require.True(t, ok, "%s is a string attribute", name)
		assert.True(t, a.Computed, name)
		assert.False(t, a.Optional, name)
	}
	for _, name := range []string{"modified_by", "subscriber"} {
		a, ok := s.Attributes[name].(schema.SingleNestedAttribute)
		require.True(t, ok, "%s is a nested attribute", name)
		assert.True(t, a.Computed, name)
		assert.False(t, a.Optional, name)
	}
	retries, ok := s.Attributes["probation_retries"].(schema.Int64Attribute)
	require.True(t, ok)
	assert.True(t, retries.Computed)
	assert.False(t, retries.Optional)
}

func TestServicehookWebhookTfs_StatusValidator(t *testing.T) {
	a := tfsStringAttr(t, "", "status")
	for _, ok := range []string{"enabled", "disabledByUser"} {
		assert.False(t, tfsStringErrors(a, ok), "%q is writable", ok)
	}
	// The system-assigned states are read-only: the service refuses to be told them.
	for _, bad := range []string{"onProbation", "disabledBySystem", "disabledByInactiveIdentity", "Enabled", "disabled", ""} {
		assert.True(t, tfsStringErrors(a, bad), "%q is not writable", bad)
	}
}

func TestServicehookWebhookTfs_TeamAndSubscriberIDMustBeGUID(t *testing.T) {
	for _, name := range []string{"team_id", "subscriber_id"} {
		t.Run(name, func(t *testing.T) {
			a := tfsStringAttr(t, "", name)
			assert.False(t, tfsStringErrors(a, tfsTestTeamID))
			assert.True(t, tfsStringErrors(a, "my-team"))
			assert.True(t, tfsStringErrors(a, "66666666-6666-6666-6666"))
			assert.True(t, tfsStringErrors(a, ""))
		})
	}
}

func TestServicehookWebhookTfs_RepositoryEventsRepositoryIDMustBeGUID(t *testing.T) {
	for _, block := range []string{"repository_deleted", "repository_forked", "repository_renamed", "repository_status_changed"} {
		t.Run(block, func(t *testing.T) {
			a := tfsStringAttr(t, block, "repository_id")
			assert.False(t, tfsStringErrors(a, tfsTestRepoID))
			assert.True(t, tfsStringErrors(a, "my-repo"))
			assert.True(t, tfsStringErrors(a, "44444444-4444-4444-4444"))
		})
	}
}

func TestServicehookWebhookTfs_TfvcCheckinPathValidator(t *testing.T) {
	a := tfsStringAttr(t, "tfvc_checkin", "path")
	for _, ok := range []string{"$/", "$/Project", "$/Project/Sub Dir/file.cs", "$/a-b_c"} {
		assert.False(t, tfsStringErrors(a, ok), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "/Project", "Project", "$Project", "$/a&b", "$/a<b", "$/a>b", "$/it's", `$/a"b`} {
		assert.True(t, tfsStringErrors(a, bad), "%q must be rejected", bad)
	}
}

func TestServicehookWebhookTfs_CommentPatternValidator(t *testing.T) {
	a := tfsStringAttr(t, "work_item_commented", "comment_pattern")
	for _, ok := range []string{"x", "needs review", "  padded text", "a b", strings.Repeat("a", 1024)} {
		assert.False(t, tfsStringErrors(a, ok), "%q must be accepted", ok)
	}
	for _, bad := range []string{"", "   ", "\t", "a&b", "a<b", "a>b", "it's", `say "hi"`, "&", strings.Repeat("a", 1025)} {
		assert.True(t, tfsStringErrors(a, bad), "%q must be rejected", bad)
	}
}

func TestServicehookWebhookTfs_Expand_StatusTeamAndSubscriber(t *testing.T) {
	r := &servicehookWebhookTfsResource{}
	m := tfsExpandBase()
	m.GitPush = []gitPushModel{{}}

	sub, err := r.expandModel(context.Background(), m)
	require.NoError(t, err)
	assert.Nil(t, sub.Status, "an unset status is left to the service")
	assert.NotContains(t, *sub.PublisherInputs, "teamId")
	assert.NotContains(t, *sub.PublisherInputs, "subscriberId")

	m.Status = types.StringValue("disabledByUser")
	m.TeamID = types.StringValue(tfsTestTeamID)
	m.SubscriberID = types.StringValue(tfsTestSubscriberID)
	sub, err = r.expandModel(context.Background(), m)
	require.NoError(t, err)
	require.NotNil(t, sub.Status)
	assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *sub.Status)
	assert.Equal(t, tfsTestTeamID, (*sub.PublisherInputs)["teamId"])
	assert.Equal(t, tfsTestSubscriberID, (*sub.PublisherInputs)["subscriberId"])
	assert.Equal(t, tfsTestProjectID, (*sub.PublisherInputs)["projectId"])

	// An unknown status (not yet resolved) is not sent either.
	m.Status = types.StringUnknown()
	sub, err = r.expandModel(context.Background(), m)
	require.NoError(t, err)
	assert.Nil(t, sub.Status)
}

func TestServicehookWebhookTfs_Create_ServerFieldsComeFromTheWriteResponse(t *testing.T) {
	r, m := tfsTestResource(t)

	plan := tfsPlanBase(t)
	plan["status"] = tfsStr("disabledByUser")
	plan["team_id"] = tfsStr(tfsTestTeamID)
	plan["subscriber_id"] = tfsStr(tfsTestSubscriberID)
	plan["git_push"] = tfsBlock(t, "git_push", nil)

	var sent *servicehooks.Subscription
	// No GetSubscription expectation: state is built from the write's response.
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sent = args.Subscription
			return tfsTestSubscriptionWithServerFields("git.push", servicehooks.SubscriptionStatusValues.DisabledByUser,
				map[string]string{"teamId": tfsTestTeamID, "subscriberId": tfsTestSubscriberID}), nil
		},
	)

	resp := &resource.CreateResponse{State: tfsEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Status)
	assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *sent.Status)

	got := tfsStateModel(t, resp.State)
	assert.Equal(t, "disabledByUser", got.Status.ValueString())
	assert.Equal(t, tfsTestTeamID, got.TeamID.ValueString())
	assert.Equal(t, tfsTestSubscriberID, got.SubscriberID.ValueString())
	assert.Equal(t, tfsTestTfsSubID, got.TfsSubscriptionID.ValueString())
	assert.Equal(t, tfsTestModified.Format(time.RFC3339Nano), got.ModifiedDate.ValueString())
	assert.Equal(t, tfsTestRetried.Format(time.RFC3339Nano), got.LastProbationRetryDate.ValueString())
	assert.Equal(t, int64(3), got.ProbationRetries.ValueInt64())
	assert.Equal(t, "Test Modifier", tfsObjectString(t, got.ModifiedBy, "display_name"))
	assert.Equal(t, "99999999-9999-9999-9999-999999999999", tfsObjectString(t, got.ModifiedBy, "id"))
	assert.Equal(t, "Test Subscriber", tfsObjectString(t, got.Subscriber, "display_name"))
	assert.Equal(t, "subscriber@example.invalid", tfsObjectString(t, got.Subscriber, "unique_name"))
}

func TestServicehookWebhookTfs_Create_ServerFieldsAbsentAreNullNotUnknown(t *testing.T) {
	r, m := tfsTestResource(t)
	plan := tfsPlanBase(t)
	plan["git_push"] = tfsBlock(t, "git_push", nil)
	// The service sent none of the optional server fields.
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(tfsTestSubscription("git.push", nil, nil), nil)

	resp := &resource.CreateResponse{State: tfsEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := tfsStateModel(t, resp.State)
	for name, v := range map[string]interface{ IsUnknown() bool }{
		"status": got.Status, "team_id": got.TeamID, "subscriber_id": got.SubscriberID,
		"tfs_subscription_id": got.TfsSubscriptionID, "modified_date": got.ModifiedDate,
		"last_probation_retry_date": got.LastProbationRetryDate, "probation_retries": got.ProbationRetries,
		"modified_by": got.ModifiedBy, "subscriber": got.Subscriber,
	} {
		assert.False(t, v.IsUnknown(), "%s must be resolved after apply", name)
	}
	assert.True(t, got.TeamID.IsNull())
	assert.True(t, got.ModifiedBy.IsNull())
	assert.True(t, got.ProbationRetries.IsNull())
}

func TestServicehookWebhookTfs_Update_StatusIsSentAndComesFromTheWriteResponse(t *testing.T) {
	r, m := tfsTestResource(t)

	plan := tfsPriorState(t)
	plan["status"] = tfsStr("disabledByUser")

	var sent *servicehooks.Subscription
	// The stale-read case: the write's response carries the new status while a
	// read straight after might still say "enabled". Only the write is expected.
	m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			sent = args.Subscription
			return tfsTestSubscriptionWithServerFields("git.push", servicehooks.SubscriptionStatusValues.DisabledByUser, nil), nil
		},
	)

	prior := tfsPriorState(t)
	prior["status"] = tfsStr("enabled")
	resp := &resource.UpdateResponse{State: tfsState(t, prior)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsPlan(t, plan), State: tfsState(t, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent.Status)
	assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *sent.Status)
	got := tfsStateModel(t, resp.State)
	assert.Equal(t, "disabledByUser", got.Status.ValueString())
	assert.Equal(t, tfsTestModified.Format(time.RFC3339Nano), got.ModifiedDate.ValueString(), "modified_date is the write's own")
}

func TestServicehookWebhookTfs_Read_ShowsASystemDisabledSubscription(t *testing.T) {
	for _, status := range []servicehooks.SubscriptionStatus{
		servicehooks.SubscriptionStatusValues.DisabledBySystem,
		servicehooks.SubscriptionStatusValues.OnProbation,
		servicehooks.SubscriptionStatusValues.DisabledByInactiveIdentity,
	} {
		t.Run(string(status), func(t *testing.T) {
			r, m := tfsTestResource(t)
			m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
				tfsTestSubscriptionWithServerFields("git.push", status, nil), nil,
			)

			vals := tfsPriorState(t)
			vals["status"] = tfsStr("enabled")
			resp := &resource.ReadResponse{State: tfsState(t, vals)}
			r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			got := tfsStateModel(t, resp.State)
			assert.Equal(t, string(status), got.Status.ValueString(), "drift from the configured status is visible")
			assert.Equal(t, int64(3), got.ProbationRetries.ValueInt64())
		})
	}
}

func TestServicehookWebhookTfs_Read_ImportedHookHasTheServerFields(t *testing.T) {
	r, m := tfsTestResource(t)
	m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		tfsTestSubscriptionWithServerFields("git.push", servicehooks.SubscriptionStatusValues.Enabled,
			map[string]string{"teamId": tfsTestTeamID}), nil,
	)

	vals := tfsNullValues(tfsTestObjectType(t))
	vals["id"] = tfsStr(tfsTestSubID)
	resp := &resource.ReadResponse{State: tfsState(t, vals)}
	r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := tfsStateModel(t, resp.State)
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, tfsTestTeamID, got.TeamID.ValueString())
	assert.True(t, got.SubscriberID.IsNull(), "an input the service does not hold is null")
	assert.Equal(t, tfsTestTfsSubID, got.TfsSubscriptionID.ValueString())
}

func TestServicehookWebhookTfs_Update_SubscriberMissingFromTheWriteResponseIsRead(t *testing.T) {
	t.Run("filled from the subscription", func(t *testing.T) {
		r, m := tfsTestResource(t)
		replaced := tfsTestSubscription("git.push", nil, nil) // no subscriber
		m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(replaced, nil)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			tfsTestSubscriptionWithServerFields("git.push", servicehooks.SubscriptionStatusValues.Enabled, nil), nil,
		)

		prior := tfsPriorState(t)
		resp := &resource.UpdateResponse{State: tfsState(t, prior)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: tfsPlan(t, tfsPriorState(t)), State: tfsState(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, 0, resp.Diagnostics.WarningsCount())

		got := tfsStateModel(t, resp.State)
		assert.Equal(t, "Test Subscriber", tfsObjectString(t, got.Subscriber, "display_name"))
	})

	t.Run("a failed read is a warning and leaves it null", func(t *testing.T) {
		r, m := tfsTestResource(t)
		m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(tfsTestSubscription("git.push", nil, nil), nil)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

		prior := tfsPriorState(t)
		resp := &resource.UpdateResponse{State: tfsState(t, prior)}
		r.Update(context.Background(), resource.UpdateRequest{Plan: tfsPlan(t, tfsPriorState(t)), State: tfsState(t, prior)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, 1, resp.Diagnostics.WarningsCount())

		got := tfsStateModel(t, resp.State)
		assert.True(t, got.Subscriber.IsNull())
		assert.False(t, got.Subscriber.IsUnknown())
	})
}
