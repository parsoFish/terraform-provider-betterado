package servicehook

import (
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	sqpPublisherID = "pipelines"
	sqpConsumerID  = "azureStorageQueue"
	sqpActionID    = "enqueue"

	sqpEventStageState       = "ms.vss-pipelines.stage-state-changed-event"
	sqpEventRunState         = "ms.vss-pipelines.run-state-changed-event"
	sqpEventJobState         = "ms.vss-pipelines.job-state-changed-event"
	sqpEventApprovalPending  = "ms.vss-pipelinechecks-events.approval-pending"
	sqpEventApprovalComplete = "ms.vss-pipelinechecks-events.approval-completed"
	sqpEventCheckUpdated     = "ms.vss-pipelinechecks-events.check-updated-event"

	sqpDefaultResourceVersion      = "5.1-preview.1"
	sqpCheckUpdatedResourceVersion = "1.0-preview.1"
)

// sqpKnown reports whether a configured string carries a usable value.
func sqpKnown(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// sqpSetInput adds key to inputs only when v carries a value, so an unset
// optional filter is never sent as an empty string.
func sqpSetInput(inputs map[string]string, key string, v types.String) {
	if sqpKnown(v) {
		inputs[key] = v.ValueString()
	}
}

// sqpSetPayloadInput sends a payload option unless it is unset or "all", which
// is the service default and is expressed by leaving the input out.
func sqpSetPayloadInput(inputs map[string]string, key string, v types.String) {
	if sqpKnown(v) && v.ValueString() != sqpPayloadAll {
		inputs[key] = v.ValueString()
	}
}

// sqpWantedStatus returns the explicitly configured status, or "" when unset.
func sqpWantedStatus(model servicehookStorageQueuePipelinesModel) string {
	if sqpKnown(model.Status) {
		return model.Status.ValueString()
	}
	return ""
}

func sqpHasStatus(sub *servicehooks.Subscription, wanted string) bool {
	return sub != nil && sub.Status != nil && string(*sub.Status) == wanted
}

// sqpEventResourceVersion is the resource version the event type serves.
func sqpEventResourceVersion(eventType string) string {
	if eventType == sqpEventCheckUpdated {
		return sqpCheckUpdatedResourceVersion
	}
	return sqpDefaultResourceVersion
}

// sqpEvent is the event selected by the configured block.
type sqpEvent struct {
	eventType string
	inputs    map[string]string
}

// sqpExpandEvent maps the single configured event block to its event type and publisher inputs.
// Exactly one block is enforced by the config validator; no block yields a zero value.
func sqpExpandEvent(model servicehookStorageQueuePipelinesModel) sqpEvent {
	inputs := map[string]string{}
	switch {
	case len(model.StageStateChangedEvent) > 0:
		ev := model.StageStateChangedEvent[0]
		sqpSetInput(inputs, "pipelineId", ev.PipelineID)
		sqpSetInput(inputs, "stageNameId", ev.StageName)
		sqpSetInput(inputs, "stageStateId", ev.StageStateFilter)
		sqpSetInput(inputs, "stageResultId", ev.StageResultFilter)
		return sqpEvent{eventType: sqpEventStageState, inputs: inputs}
	case len(model.RunStateChangedEvent) > 0:
		ev := model.RunStateChangedEvent[0]
		sqpSetInput(inputs, "pipelineId", ev.PipelineID)
		sqpSetInput(inputs, "runStateId", ev.RunStateFilter)
		sqpSetInput(inputs, "runResultId", ev.RunResultFilter)
		return sqpEvent{eventType: sqpEventRunState, inputs: inputs}
	case len(model.JobStateChangedEvent) > 0:
		ev := model.JobStateChangedEvent[0]
		sqpSetInput(inputs, "pipelineId", ev.PipelineID)
		sqpSetInput(inputs, "stageNameId", ev.StageName)
		sqpSetInput(inputs, "jobNameId", ev.JobName)
		sqpSetInput(inputs, "jobStateId", ev.JobStateFilter)
		sqpSetInput(inputs, "jobResultId", ev.JobResultFilter)
		return sqpEvent{eventType: sqpEventJobState, inputs: inputs}
	case len(model.ApprovalPendingEvent) > 0:
		sqpSetApprovalInputs(inputs, model.ApprovalPendingEvent[0])
		return sqpEvent{eventType: sqpEventApprovalPending, inputs: inputs}
	case len(model.ApprovalCompletedEvent) > 0:
		sqpSetApprovalInputs(inputs, model.ApprovalCompletedEvent[0])
		return sqpEvent{eventType: sqpEventApprovalComplete, inputs: inputs}
	case len(model.CheckUpdatedEvent) > 0:
		sqpSetInput(inputs, "resourceType", model.CheckUpdatedEvent[0].ResourceType)
		return sqpEvent{eventType: sqpEventCheckUpdated, inputs: inputs}
	}
	return sqpEvent{inputs: inputs}
}

func sqpSetApprovalInputs(inputs map[string]string, ev approvalEventModel) {
	sqpSetInput(inputs, "pipelineId", ev.PipelineID)
	sqpSetInput(inputs, "stageName", ev.StageName)
	sqpSetInput(inputs, "environmentName", ev.EnvironmentName)
}

func (r *servicehookStorageQueuePipelinesResource) expandModel(model servicehookStorageQueuePipelinesModel) *servicehooks.Subscription {
	event := sqpExpandEvent(model)

	publisherInputs := event.inputs
	publisherInputs["projectId"] = model.ProjectID.ValueString()
	sqpSetInput(publisherInputs, "teamId", model.TeamID)
	sqpSetInput(publisherInputs, "subscriberId", model.SubscriberID)

	consumerInputs := map[string]string{
		"accountName": model.AccountName.ValueString(),
		"accountKey":  model.AccountKey.ValueString(),
		"queueName":   model.QueueName.ValueString(),
		"visiTimeout": strconv.FormatInt(model.VisiTimeout.ValueInt64(), 10),
		"ttl":         strconv.FormatInt(model.TTL.ValueInt64(), 10),
	}
	sqpSetPayloadInput(consumerInputs, "resourceDetailsToSend", model.ResourceDetailsToSend)
	sqpSetPayloadInput(consumerInputs, "messagesToSend", model.MessagesToSend)
	sqpSetPayloadInput(consumerInputs, "detailedMessagesToSend", model.DetailedMessagesToSend)
	sqpSetInput(consumerInputs, "businessJustification", model.BusinessJustification)

	resourceVersion := sqpEventResourceVersion(event.eventType)
	if sqpKnown(model.ResourceVersion) {
		resourceVersion = model.ResourceVersion.ValueString()
	}

	subscription := &servicehooks.Subscription{
		ConsumerActionId: converter.String(sqpActionID),
		ConsumerId:       converter.String(sqpConsumerID),
		ConsumerInputs:   &consumerInputs,
		EventType:        &event.eventType,
		PublisherId:      converter.String(sqpPublisherID),
		PublisherInputs:  &publisherInputs,
		ResourceVersion:  &resourceVersion,
	}
	if wanted := sqpWantedStatus(model); wanted != "" {
		status := servicehooks.SubscriptionStatus(wanted)
		subscription.Status = &status
	}
	return subscription
}

// ── Flatten ──────────────────────────────────────────────────────────────────

func (r *servicehookStorageQueuePipelinesResource) flattenSubscription(sub *servicehooks.Subscription, model *servicehookStorageQueuePipelinesModel) {
	if sub == nil {
		return
	}

	if sub.ConsumerInputs != nil {
		ci := *sub.ConsumerInputs
		model.AccountName = types.StringValue(ci["accountName"])
		model.QueueName = types.StringValue(ci["queueName"])
		if v, err := strconv.ParseInt(ci["visiTimeout"], 10, 64); err == nil {
			model.VisiTimeout = types.Int64Value(v)
		}
		if v, err := strconv.ParseInt(ci["ttl"], 10, 64); err == nil {
			model.TTL = types.Int64Value(v)
		}
		model.ResourceDetailsToSend = sqpPayloadValue(ci["resourceDetailsToSend"])
		model.MessagesToSend = sqpPayloadValue(ci["messagesToSend"])
		model.DetailedMessagesToSend = sqpPayloadValue(ci["detailedMessagesToSend"])
		model.BusinessJustification = sqpOptionalString(ci["businessJustification"])
	}

	eventType := ""
	if sub.EventType != nil {
		eventType = *sub.EventType
	}
	if sub.PublisherInputs != nil {
		pi := *sub.PublisherInputs
		model.ProjectID = types.StringValue(pi["projectId"])
		model.TeamID = sqpOptionalString(pi["teamId"])
		model.SubscriberID = sqpOptionalString(pi["subscriberId"])
		sqpFlattenEvent(eventType, pi, model)
	}

	model.Status = sqpStatusValue(sub.Status)
	model.ResourceVersion = types.StringValue(sqpEventResourceVersion(eventType))
	if sub.ResourceVersion != nil && *sub.ResourceVersion != "" {
		model.ResourceVersion = types.StringValue(*sub.ResourceVersion)
	}
	model.CreatedBy = sqpIdentityID(sub.CreatedBy)
	model.CreatedDate = sqpTimeValue(sub.CreatedDate)
	model.ModifiedBy = sqpIdentityID(sub.ModifiedBy)
	model.ModifiedDate = sqpTimeValue(sub.ModifiedDate)
	model.EventDescription = sqpStringPtr(sub.EventDescription)
	model.ActionDescription = sqpStringPtr(sub.ActionDescription)
	model.LastProbationRetryDate = sqpTimeValue(sub.LastProbationRetryDate)
	model.ProbationRetries = types.Int64Value(0)
	if sub.ProbationRetries != nil {
		model.ProbationRetries = types.Int64Value(int64(*sub.ProbationRetries))
	}
}

// sqpFlattenEvent fills the block matching eventType and empties the others.
func sqpFlattenEvent(eventType string, pi map[string]string, model *servicehookStorageQueuePipelinesModel) {
	model.StageStateChangedEvent = []stageStateChangedEventModel{}
	model.RunStateChangedEvent = []runStateChangedEventModel{}
	model.JobStateChangedEvent = []jobStateChangedEventModel{}
	model.ApprovalPendingEvent = []approvalEventModel{}
	model.ApprovalCompletedEvent = []approvalEventModel{}
	model.CheckUpdatedEvent = []checkUpdatedEventModel{}

	switch eventType {
	case sqpEventStageState:
		model.StageStateChangedEvent = []stageStateChangedEventModel{{
			PipelineID:        sqpOptionalString(pi["pipelineId"]),
			StageName:         sqpOptionalString(pi["stageNameId"]),
			StageStateFilter:  sqpOptionalString(pi["stageStateId"]),
			StageResultFilter: sqpOptionalString(pi["stageResultId"]),
		}}
	case sqpEventRunState:
		model.RunStateChangedEvent = []runStateChangedEventModel{{
			PipelineID:      sqpOptionalString(pi["pipelineId"]),
			RunStateFilter:  sqpOptionalString(pi["runStateId"]),
			RunResultFilter: sqpOptionalString(pi["runResultId"]),
		}}
	case sqpEventJobState:
		model.JobStateChangedEvent = []jobStateChangedEventModel{{
			PipelineID:      sqpOptionalString(pi["pipelineId"]),
			StageName:       sqpOptionalString(pi["stageNameId"]),
			JobName:         sqpOptionalString(pi["jobNameId"]),
			JobStateFilter:  sqpOptionalString(pi["jobStateId"]),
			JobResultFilter: sqpOptionalString(pi["jobResultId"]),
		}}
	case sqpEventApprovalPending:
		model.ApprovalPendingEvent = []approvalEventModel{sqpFlattenApproval(pi)}
	case sqpEventApprovalComplete:
		model.ApprovalCompletedEvent = []approvalEventModel{sqpFlattenApproval(pi)}
	case sqpEventCheckUpdated:
		model.CheckUpdatedEvent = []checkUpdatedEventModel{{ResourceType: sqpOptionalString(pi["resourceType"])}}
	}
}

func sqpFlattenApproval(pi map[string]string) approvalEventModel {
	return approvalEventModel{
		PipelineID:      sqpOptionalString(pi["pipelineId"]),
		StageName:       sqpOptionalString(pi["stageName"]),
		EnvironmentName: sqpOptionalString(pi["environmentName"]),
	}
}

// sqpPayloadValue reads a payload option: an empty or missing value is the service default, "all".
func sqpPayloadValue(v string) types.String {
	if v == "" {
		return types.StringValue(sqpPayloadAll)
	}
	return types.StringValue(v)
}

func sqpStatusValue(s *servicehooks.SubscriptionStatus) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*s))
}

func sqpStringPtr(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// sqpIdentityID exposes an identity reference by its ID.
func sqpIdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.Id == nil {
		return types.StringNull()
	}
	return types.StringValue(*ref.Id)
}

// sqpTimeValue renders a service timestamp as RFC 3339 in UTC; a missing one is null.
func sqpTimeValue(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// sqpOptionalString converts an ADO string value to types.String.
// ADO returns "" for unset optional fields; we preserve null so that the plan
// (which holds null for unset Optional attributes) matches the read-back state
// and Terraform does not report a "Provider produced inconsistent result" error.
func sqpOptionalString(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}
