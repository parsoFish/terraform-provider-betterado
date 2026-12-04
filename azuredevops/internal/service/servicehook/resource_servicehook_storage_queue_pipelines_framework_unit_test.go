//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	sqpTestProjectID = "11111111-1111-1111-1111-111111111111"
	sqpTestSubID     = "22222222-2222-2222-2222-222222222222"
	sqpTestKey       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func sqpSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	(&servicehookStorageQueuePipelinesResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func sqpBaseModel() servicehookStorageQueuePipelinesModel {
	return servicehookStorageQueuePipelinesModel{
		ID:                     types.StringUnknown(),
		ProjectID:              types.StringValue(sqpTestProjectID),
		AccountName:            types.StringValue("acct"),
		AccountKey:             types.StringValue(sqpTestKey),
		QueueName:              types.StringValue("my-queue"),
		VisiTimeout:            types.Int64Value(0),
		TTL:                    types.Int64Value(604800),
		Status:                 types.StringUnknown(),
		ResourceVersion:        types.StringUnknown(),
		ResourceDetailsToSend:  types.StringUnknown(),
		MessagesToSend:         types.StringUnknown(),
		DetailedMessagesToSend: types.StringUnknown(),
		BusinessJustification:  types.StringNull(),
		TeamID:                 types.StringNull(),
		SubscriberID:           types.StringNull(),
		CreatedBy:              types.StringUnknown(),
		CreatedDate:            types.StringUnknown(),
		ModifiedBy:             types.StringUnknown(),
		ModifiedDate:           types.StringUnknown(),
		EventDescription:       types.StringUnknown(),
		ActionDescription:      types.StringUnknown(),
		ProbationRetries:       types.Int64Unknown(),
		LastProbationRetryDate: types.StringUnknown(),
		RunStateChangedEvent: []runStateChangedEventModel{{
			PipelineID:      types.StringNull(),
			RunStateFilter:  types.StringValue("Completed"),
			RunResultFilter: types.StringValue("Succeeded"),
		}},
	}
}

func sqpPlan(t *testing.T, m servicehookStorageQueuePipelinesModel) tfsdk.Plan {
	t.Helper()
	s := sqpSchema(t).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func sqpState(t *testing.T, m servicehookStorageQueuePipelinesModel) tfsdk.State {
	t.Helper()
	s := sqpSchema(t).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func sqpEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := sqpSchema(t).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

func sqpNewResource(t *testing.T) (*servicehookStorageQueuePipelinesResource, *azdosdkmocks.MockServicehooksClient) {
	t.Helper()
	m := azdosdkmocks.NewMockServicehooksClient(gomock.NewController(t))
	return &servicehookStorageQueuePipelinesResource{client: &client.AggregatedClient{ServiceHooksClient: m, Ctx: context.Background()}}, m
}

func sqpIdentity(id string) *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: converter.String(id), DisplayName: converter.String("Someone")}
}

func sqpSubscription(status string, eventType string, publisher map[string]string) *servicehooks.Subscription {
	id := uuid.MustParse(sqpTestSubID)
	st := servicehooks.SubscriptionStatus(status)
	pi := map[string]string{"projectId": sqpTestProjectID}
	for k, v := range publisher {
		pi[k] = v
	}
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)}
	return &servicehooks.Subscription{
		Id:               &id,
		Status:           &st,
		EventType:        converter.String(eventType),
		ConsumerInputs:   &map[string]string{"accountName": "acct", "queueName": "my-queue", "visiTimeout": "0", "ttl": "604800"},
		PublisherInputs:  &pi,
		ResourceVersion:  converter.String("5.1-preview.1"),
		CreatedBy:        sqpIdentity("c1"),
		CreatedDate:      &created,
		ModifiedBy:       sqpIdentity("m1"),
		ModifiedDate:     &created,
		EventDescription: converter.String("a run completes"),
		ActionDescription: converter.String(
			"Enqueue a message",
		),
	}
}

// ── validators ───────────────────────────────────────────────────────────────

func sqpRunStringValidators(t *testing.T, name, value string) bool {
	t.Helper()
	attr := sqpSchema(t).Schema.Attributes[name]
	require.NotNil(t, attr, name)
	validators := attr.(interface {
		StringValidators() []validator.String
	}).StringValidators()
	require.NotEmpty(t, validators, "%s must carry validators", name)
	ok := true
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			ok = false
		}
	}
	return ok
}

func sqpRunInt64Validators(t *testing.T, name string, value int64) bool {
	t.Helper()
	attr := sqpSchema(t).Schema.Attributes[name]
	validators := attr.(interface {
		Int64Validators() []validator.Int64
	}).Int64Validators()
	require.NotEmpty(t, validators, "%s must carry validators", name)
	ok := true
	for _, v := range validators {
		resp := &validator.Int64Response{}
		v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
		if resp.Diagnostics.HasError() {
			ok = false
		}
	}
	return ok
}

func TestServicehookStorageQueuePipelines_Validators(t *testing.T) {
	stringCases := []struct {
		attr   string
		value  string
		accept bool
	}{
		{"queue_name", "abc", true},
		{"queue_name", "my-queue-1", true},
		{"queue_name", strings.Repeat("a", 63), true},
		{"queue_name", "ab", false},
		{"queue_name", strings.Repeat("a", 64), false},
		{"queue_name", "My-Queue", false},
		{"queue_name", "-queue", false},
		{"queue_name", "queue-", false},
		{"queue_name", "queue_name", false},
		{"account_name", "a", true},
		{"account_name", strings.Repeat("a", 100), true},
		{"account_name", "", false},
		{"account_name", strings.Repeat("a", 101), false},
		{"status", "enabled", true},
		{"status", "disabledByUser", true},
		{"status", "onProbation", false},
		{"status", "disabledBySystem", false},
		{"resource_details_to_send", "all", true},
		{"resource_details_to_send", "minimal", true},
		{"resource_details_to_send", "none", true},
		{"resource_details_to_send", "text", false},
		{"messages_to_send", "markdown", true},
		{"messages_to_send", "minimal", false},
		{"detailed_messages_to_send", "html", true},
		{"detailed_messages_to_send", "bogus", false},
		{"business_justification", strings.Repeat("x", 1024), true},
		{"business_justification", strings.Repeat("x", 1025), false},
		{"team_id", sqpTestProjectID, true},
		{"team_id", "not-a-guid", false},
		{"subscriber_id", sqpTestProjectID, true},
		{"subscriber_id", "not-a-guid", false},
	}
	for _, c := range stringCases {
		t.Run(c.attr+"/"+c.value, func(t *testing.T) {
			assert.Equal(t, c.accept, sqpRunStringValidators(t, c.attr, c.value))
		})
	}

	intCases := []struct {
		attr   string
		value  int64
		accept bool
	}{
		{"visi_timeout", 0, true},
		{"visi_timeout", 604800, true},
		{"visi_timeout", -1, false},
		{"visi_timeout", 604801, false},
		{"ttl", 1, true},
		{"ttl", 604800, true},
		{"ttl", 0, false},
		{"ttl", 604801, false},
	}
	for _, c := range intCases {
		t.Run(c.attr+"/int", func(t *testing.T) {
			assert.Equal(t, c.accept, sqpRunInt64Validators(t, c.attr, c.value))
		})
	}
}

func TestServicehookStorageQueuePipelines_NestedEventValidators(t *testing.T) {
	blocks := sqpSchema(t).Schema.Blocks
	for _, c := range []struct {
		block, attr, value string
		accept             bool
	}{
		{"job_state_changed_event", "job_state_filter", "Running", true},
		{"job_state_changed_event", "job_state_filter", "NotStarted", false},
		{"job_state_changed_event", "job_result_filter", "Skipped", true},
		{"job_state_changed_event", "job_result_filter", "Nope", false},
		{"stage_state_changed_event", "stage_state_filter", "NotStarted", true},
		{"run_state_changed_event", "run_result_filter", "Rejected", false},
	} {
		t.Run(c.block+"/"+c.attr+"/"+c.value, func(t *testing.T) {
			attr := blocks[c.block].(schema.ListNestedBlock).NestedObject.Attributes[c.attr].(schema.StringAttribute)
			ok := true
			for _, v := range attr.Validators {
				resp := &validator.StringResponse{}
				v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(c.value)}, resp)
				ok = ok && !resp.Diagnostics.HasError()
			}
			assert.Equal(t, c.accept, ok)
		})
	}
}

// ── exactly one event block ──────────────────────────────────────────────────

func TestServicehookStorageQueuePipelines_ExactlyOneEventBlock(t *testing.T) {
	validate := func(t *testing.T, m servicehookStorageQueuePipelinesModel) bool {
		t.Helper()
		s := sqpSchema(t).Schema
		st := sqpState(t, m)
		resp := &resource.ValidateConfigResponse{}
		sqpExactlyOneEventValidator{}.ValidateResource(context.Background(),
			resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
		return !resp.Diagnostics.HasError()
	}

	none := sqpBaseModel()
	none.RunStateChangedEvent = nil
	assert.False(t, validate(t, none), "no event block must be rejected")

	noneEmpty := sqpBaseModel()
	noneEmpty.RunStateChangedEvent = []runStateChangedEventModel{}
	assert.False(t, validate(t, noneEmpty), "empty lists count as no block")

	one := sqpBaseModel()
	assert.True(t, validate(t, one))

	check := sqpBaseModel()
	check.RunStateChangedEvent = nil
	check.CheckUpdatedEvent = []checkUpdatedEventModel{{ResourceType: types.StringNull()}}
	assert.True(t, validate(t, check))

	two := sqpBaseModel()
	two.JobStateChangedEvent = []jobStateChangedEventModel{{}}
	assert.False(t, validate(t, two), "two event blocks must be rejected")

	twoSame := sqpBaseModel()
	twoSame.RunStateChangedEvent = append(twoSame.RunStateChangedEvent, twoSame.RunStateChangedEvent[0])
	assert.False(t, validate(t, twoSame), "the same block twice must be rejected")
}

// ── expand ───────────────────────────────────────────────────────────────────

func TestServicehookStorageQueuePipelines_ExpandEvents(t *testing.T) {
	r := &servicehookStorageQueuePipelinesResource{}
	cases := []struct {
		name      string
		mutate    func(*servicehookStorageQueuePipelinesModel)
		eventType string
		version   string
		inputs    map[string]string
	}{
		{
			"run", func(m *servicehookStorageQueuePipelinesModel) {}, sqpEventRunState, "5.1-preview.1",
			map[string]string{"projectId": sqpTestProjectID, "runStateId": "Completed", "runResultId": "Succeeded"},
		},
		{"stage", func(m *servicehookStorageQueuePipelinesModel) {
			m.RunStateChangedEvent = nil
			m.StageStateChangedEvent = []stageStateChangedEventModel{{StageName: types.StringValue("deploy"), StageStateFilter: types.StringValue("Running"), PipelineID: types.StringNull(), StageResultFilter: types.StringNull()}}
		}, sqpEventStageState, "5.1-preview.1", map[string]string{"projectId": sqpTestProjectID, "stageNameId": "deploy", "stageStateId": "Running"}},
		{"job", func(m *servicehookStorageQueuePipelinesModel) {
			m.RunStateChangedEvent = nil
			m.JobStateChangedEvent = []jobStateChangedEventModel{{
				PipelineID: types.StringValue("7"), StageName: types.StringValue("s"), JobName: types.StringValue("j"),
				JobStateFilter: types.StringValue("Completed"), JobResultFilter: types.StringValue("Failed"),
			}}
		}, sqpEventJobState, "5.1-preview.1", map[string]string{"projectId": sqpTestProjectID, "pipelineId": "7", "stageNameId": "s", "jobNameId": "j", "jobStateId": "Completed", "jobResultId": "Failed"}},
		{"approval-pending", func(m *servicehookStorageQueuePipelinesModel) {
			m.RunStateChangedEvent = nil
			m.ApprovalPendingEvent = []approvalEventModel{{PipelineID: types.StringValue("7"), StageName: types.StringNull(), EnvironmentName: types.StringValue("prod")}}
		}, sqpEventApprovalPending, "5.1-preview.1", map[string]string{"projectId": sqpTestProjectID, "pipelineId": "7", "environmentName": "prod"}},
		{"approval-completed", func(m *servicehookStorageQueuePipelinesModel) {
			m.RunStateChangedEvent = nil
			m.ApprovalCompletedEvent = []approvalEventModel{{PipelineID: types.StringNull(), StageName: types.StringValue("s"), EnvironmentName: types.StringNull()}}
		}, sqpEventApprovalComplete, "5.1-preview.1", map[string]string{"projectId": sqpTestProjectID, "stageName": "s"}},
		{"check-updated", func(m *servicehookStorageQueuePipelinesModel) {
			m.RunStateChangedEvent = nil
			m.CheckUpdatedEvent = []checkUpdatedEventModel{{ResourceType: types.StringValue("environment")}}
		}, sqpEventCheckUpdated, "1.0-preview.1", map[string]string{"projectId": sqpTestProjectID, "resourceType": "environment"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := sqpBaseModel()
			c.mutate(&m)
			sub := r.expandModel(m)
			assert.Equal(t, c.eventType, *sub.EventType)
			assert.Equal(t, c.version, *sub.ResourceVersion)
			assert.Equal(t, c.inputs, *sub.PublisherInputs)
			assert.Equal(t, "pipelines", *sub.PublisherId)
			assert.Equal(t, "azureStorageQueue", *sub.ConsumerId)
			assert.Equal(t, "enqueue", *sub.ConsumerActionId)
			assert.Nil(t, sub.Status, "an unset status is not sent")
		})
	}
}

func TestServicehookStorageQueuePipelines_ExpandWritableFields(t *testing.T) {
	r := &servicehookStorageQueuePipelinesResource{}
	m := sqpBaseModel()
	m.Status = types.StringValue("disabledByUser")
	m.ResourceVersion = types.StringValue("5.1-preview.9")
	m.ResourceDetailsToSend = types.StringValue("minimal")
	m.MessagesToSend = types.StringValue("all")
	m.DetailedMessagesToSend = types.StringValue("markdown")
	m.BusinessJustification = types.StringValue("audit")
	m.TeamID = types.StringValue("33333333-3333-3333-3333-333333333333")
	m.SubscriberID = types.StringValue("44444444-4444-4444-4444-444444444444")

	sub := r.expandModel(m)
	assert.Equal(t, servicehooks.SubscriptionStatus("disabledByUser"), *sub.Status)
	assert.Equal(t, "5.1-preview.9", *sub.ResourceVersion, "a configured resource_version overrides the default")
	ci := *sub.ConsumerInputs
	assert.Equal(t, "minimal", ci["resourceDetailsToSend"])
	assert.NotContains(t, ci, "messagesToSend", `"all" is the service default and is left out`)
	assert.Equal(t, "markdown", ci["detailedMessagesToSend"])
	assert.Equal(t, "audit", ci["businessJustification"])
	pi := *sub.PublisherInputs
	assert.Equal(t, "33333333-3333-3333-3333-333333333333", pi["teamId"])
	assert.Equal(t, "44444444-4444-4444-4444-444444444444", pi["subscriberId"])

	unset := r.expandModel(sqpBaseModel())
	assert.NotContains(t, *unset.ConsumerInputs, "resourceDetailsToSend")
	assert.NotContains(t, *unset.ConsumerInputs, "businessJustification")
	assert.NotContains(t, *unset.PublisherInputs, "teamId")
}

// ── flatten ──────────────────────────────────────────────────────────────────

func TestServicehookStorageQueuePipelines_FlattenComputedFields(t *testing.T) {
	r := &servicehookStorageQueuePipelinesResource{}
	sub := sqpSubscription("enabled", sqpEventRunState, map[string]string{"runStateId": "Completed", "teamId": "t1"})
	retry := byte(3)
	sub.ProbationRetries = &retry
	later := azuredevops.Time{Time: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)}
	sub.LastProbationRetryDate = &later
	(*sub.ConsumerInputs)["messagesToSend"] = "text"
	(*sub.ConsumerInputs)["businessJustification"] = "why"

	var m servicehookStorageQueuePipelinesModel
	r.flattenSubscription(sub, &m)

	assert.Equal(t, "enabled", m.Status.ValueString())
	assert.Equal(t, "5.1-preview.1", m.ResourceVersion.ValueString())
	assert.Equal(t, "c1", m.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-04T01:02:03Z", m.CreatedDate.ValueString())
	assert.Equal(t, "m1", m.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-04T01:02:03Z", m.ModifiedDate.ValueString())
	assert.Equal(t, "a run completes", m.EventDescription.ValueString())
	assert.Equal(t, "Enqueue a message", m.ActionDescription.ValueString())
	assert.Equal(t, int64(3), m.ProbationRetries.ValueInt64())
	assert.Equal(t, "2026-12-05T00:00:00Z", m.LastProbationRetryDate.ValueString())
	assert.Equal(t, "t1", m.TeamID.ValueString())
	assert.True(t, m.SubscriberID.IsNull())
	assert.Equal(t, "all", m.ResourceDetailsToSend.ValueString(), "a missing payload option reads as the default")
	assert.Equal(t, "text", m.MessagesToSend.ValueString())
	assert.Equal(t, "why", m.BusinessJustification.ValueString())
	require.Len(t, m.RunStateChangedEvent, 1)
	assert.Equal(t, "Completed", m.RunStateChangedEvent[0].RunStateFilter.ValueString())
	assert.Empty(t, m.StageStateChangedEvent)
}

func TestServicehookStorageQueuePipelines_FlattenMissingOptionalsAreKnown(t *testing.T) {
	r := &servicehookStorageQueuePipelinesResource{}
	id := uuid.MustParse(sqpTestSubID)
	sub := &servicehooks.Subscription{
		Id:              &id,
		EventType:       converter.String(sqpEventCheckUpdated),
		PublisherInputs: &map[string]string{"projectId": sqpTestProjectID},
	}
	var m servicehookStorageQueuePipelinesModel
	r.flattenSubscription(sub, &m)

	assert.False(t, m.Status.IsUnknown())
	assert.True(t, m.Status.IsNull())
	assert.True(t, m.CreatedBy.IsNull())
	assert.True(t, m.LastProbationRetryDate.IsNull())
	assert.Equal(t, int64(0), m.ProbationRetries.ValueInt64())
	assert.Equal(t, "1.0-preview.1", m.ResourceVersion.ValueString(), "no version from the service falls back to the event's version")
	require.Len(t, m.CheckUpdatedEvent, 1)
	assert.True(t, m.CheckUpdatedEvent[0].ResourceType.IsNull())

	// A nil event type or nil subscription must not panic.
	r.flattenSubscription(&servicehooks.Subscription{PublisherInputs: &map[string]string{}}, &m)
	r.flattenSubscription(nil, &m)
}

func TestServicehookStorageQueuePipelines_FlattenRoundTripEvents(t *testing.T) {
	r := &servicehookStorageQueuePipelinesResource{}
	for _, c := range []struct {
		eventType string
		inputs    map[string]string
		check     func(*testing.T, servicehookStorageQueuePipelinesModel)
	}{
		{sqpEventStageState, map[string]string{"stageNameId": "s", "stageResultId": "Failed"}, func(t *testing.T, m servicehookStorageQueuePipelinesModel) {
			require.Len(t, m.StageStateChangedEvent, 1)
			assert.Equal(t, "s", m.StageStateChangedEvent[0].StageName.ValueString())
			assert.Equal(t, "Failed", m.StageStateChangedEvent[0].StageResultFilter.ValueString())
		}},
		{sqpEventJobState, map[string]string{"jobNameId": "j", "jobStateId": "Waiting"}, func(t *testing.T, m servicehookStorageQueuePipelinesModel) {
			require.Len(t, m.JobStateChangedEvent, 1)
			assert.Equal(t, "j", m.JobStateChangedEvent[0].JobName.ValueString())
			assert.Equal(t, "Waiting", m.JobStateChangedEvent[0].JobStateFilter.ValueString())
			assert.True(t, m.JobStateChangedEvent[0].JobResultFilter.IsNull())
		}},
		{sqpEventApprovalPending, map[string]string{"environmentName": "prod"}, func(t *testing.T, m servicehookStorageQueuePipelinesModel) {
			require.Len(t, m.ApprovalPendingEvent, 1)
			assert.Equal(t, "prod", m.ApprovalPendingEvent[0].EnvironmentName.ValueString())
			assert.Empty(t, m.ApprovalCompletedEvent)
		}},
		{sqpEventApprovalComplete, map[string]string{"stageName": "s"}, func(t *testing.T, m servicehookStorageQueuePipelinesModel) {
			require.Len(t, m.ApprovalCompletedEvent, 1)
			assert.Equal(t, "s", m.ApprovalCompletedEvent[0].StageName.ValueString())
			assert.Empty(t, m.ApprovalPendingEvent)
		}},
		{sqpEventCheckUpdated, map[string]string{"resourceType": "queue"}, func(t *testing.T, m servicehookStorageQueuePipelinesModel) {
			require.Len(t, m.CheckUpdatedEvent, 1)
			assert.Equal(t, "queue", m.CheckUpdatedEvent[0].ResourceType.ValueString())
		}},
	} {
		t.Run(c.eventType, func(t *testing.T) {
			var m servicehookStorageQueuePipelinesModel
			r.flattenSubscription(sqpSubscription("enabled", c.eventType, c.inputs), &m)
			c.check(t, m)
		})
	}
}

// ── CRUD against a mocked service ────────────────────────────────────────────

func TestServicehookStorageQueuePipelines_CreateUsesTheWriteResponse(t *testing.T) {
	r, m := sqpNewResource(t)
	// No GetSubscription expectation: a read after the write would fail the mock.
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, sqpEventRunState, *a.Subscription.EventType)
			return sqpSubscription("enabled", sqpEventRunState, map[string]string{"runStateId": "Completed", "runResultId": "Succeeded"}), nil
		})

	resp := resource.CreateResponse{State: sqpEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: sqpPlan(t, sqpBaseModel())}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got servicehookStorageQueuePipelinesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, sqpTestSubID, got.ID.ValueString())
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, sqpTestKey, got.AccountKey.ValueString())
}

func TestServicehookStorageQueuePipelines_CreateReconcilesStatus(t *testing.T) {
	r, m := sqpNewResource(t)
	gomock.InOrder(
		m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).
			Return(sqpSubscription("enabled", sqpEventRunState, map[string]string{"runStateId": "Completed", "runResultId": "Succeeded"}), nil),
		m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, a servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
				assert.Equal(t, servicehooks.SubscriptionStatus("disabledByUser"), *a.Subscription.Status)
				assert.Equal(t, sqpTestSubID, a.SubscriptionId.String())
				return sqpSubscription("disabledByUser", sqpEventRunState, map[string]string{"runStateId": "Completed", "runResultId": "Succeeded"}), nil
			}),
	)

	plan := sqpBaseModel()
	plan.Status = types.StringValue("disabledByUser")
	resp := resource.CreateResponse{State: sqpEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: sqpPlan(t, plan)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got servicehookStorageQueuePipelinesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "disabledByUser", got.Status.ValueString())
}

func TestServicehookStorageQueuePipelines_CreateStatusFailureStillRecordsTheSubscription(t *testing.T) {
	r, m := sqpNewResource(t)
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).
		Return(sqpSubscription("enabled", sqpEventRunState, nil), nil)
	m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	plan := sqpBaseModel()
	plan.Status = types.StringValue("disabledByUser")
	resp := resource.CreateResponse{State: sqpEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: sqpPlan(t, plan)}, &resp)
	require.True(t, resp.Diagnostics.HasError())

	var got servicehookStorageQueuePipelinesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, sqpTestSubID, got.ID.ValueString(), "the created subscription must not be orphaned")
}

func TestServicehookStorageQueuePipelines_UpdateUsesTheWriteResponse(t *testing.T) {
	r, m := sqpNewResource(t)
	// A read straight after the write would still return the old queue name;
	// the mock has no GetSubscription expectation, so using it fails the test.
	m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, a servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "renamed-queue", (*a.Subscription.ConsumerInputs)["queueName"])
			sub := sqpSubscription("enabled", sqpEventRunState, map[string]string{"runStateId": "Completed", "runResultId": "Succeeded"})
			(*sub.ConsumerInputs)["queueName"] = "renamed-queue"
			return sub, nil
		})

	state := sqpBaseModel()
	state.ID = types.StringValue(sqpTestSubID)
	plan := sqpBaseModel()
	plan.QueueName = types.StringValue("renamed-queue")

	resp := resource.UpdateResponse{State: sqpState(t, state)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: sqpPlan(t, plan), State: sqpState(t, state)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got servicehookStorageQueuePipelinesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "renamed-queue", got.QueueName.ValueString())
	assert.Equal(t, sqpTestKey, got.AccountKey.ValueString())
}

func TestServicehookStorageQueuePipelines_ReadNotFoundRemovesAndErrorsSurface(t *testing.T) {
	state := sqpBaseModel()
	state.ID = types.StringValue(sqpTestSubID)

	r, m := sqpNewResource(t)
	m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
	resp := resource.ReadResponse{State: sqpState(t, state)}
	r.Read(context.Background(), resource.ReadRequest{State: sqpState(t, state)}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")

	r, m = sqpNewResource(t)
	m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
	resp = resource.ReadResponse{State: sqpState(t, state)}
	r.Read(context.Background(), resource.ReadRequest{State: sqpState(t, state)}, &resp)
	assert.True(t, resp.Diagnostics.HasError(), "any other error is a diagnostic")
}

func TestServicehookStorageQueuePipelines_ReadKeepsAccountKeyAndNullAfterImport(t *testing.T) {
	r, m := sqpNewResource(t)
	m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Times(2).
		Return(sqpSubscription("enabled", sqpEventRunState, map[string]string{"runStateId": "Completed"}), nil)

	state := sqpBaseModel()
	state.ID = types.StringValue(sqpTestSubID)
	resp := resource.ReadResponse{State: sqpState(t, state)}
	r.Read(context.Background(), resource.ReadRequest{State: sqpState(t, state)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got servicehookStorageQueuePipelinesModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, sqpTestKey, got.AccountKey.ValueString())

	imported := servicehookStorageQueuePipelinesModel{ID: types.StringValue(sqpTestSubID), AccountKey: types.StringNull()}
	resp = resource.ReadResponse{State: sqpState(t, imported)}
	r.Read(context.Background(), resource.ReadRequest{State: sqpState(t, imported)}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.AccountKey.IsNull(), "an imported subscription has no account key until config supplies it")
	assert.Equal(t, "my-queue", got.QueueName.ValueString())
}
