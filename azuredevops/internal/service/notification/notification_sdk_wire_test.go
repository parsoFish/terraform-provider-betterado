//go:build all || notification_sdk_wire

package notification

import (
	"encoding/json"
	"testing"

	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A subscription as the service answers it: an Expression filter with
// criteria, a custom e-mail channel.
const notificationSDKWireExpressionSubscription = `{
  "id": "sub-1",
  "filter": {
    "type": "Expression",
    "eventType": "ms.vss-work.workitem-changed-event",
    "criteria": {
      "clauses": [
        {"fieldName": "Area Path", "index": 1, "operator": "UNDER", "value": "proj"},
        {"fieldName": "Work Item Type", "index": 2, "logicalOperator": "AND", "operator": "=", "value": "Bug"}
      ],
      "maxGroupLevel": 0
    }
  },
  "channel": {"type": "EmailHtml", "address": "someone@example.org", "useCustomAddress": true}
}`

func TestNotificationSDKWire_ExpressionFilterAndChannelDecode(t *testing.T) {
	var sub notificationapi.NotificationSubscription
	require.NoError(t, json.Unmarshal([]byte(notificationSDKWireExpressionSubscription), &sub))

	require.NotNil(t, sub.Filter)
	assert.Equal(t, "Expression", *sub.Filter.Type)
	assert.Equal(t, "ms.vss-work.workitem-changed-event", *sub.Filter.EventType)
	require.NotNil(t, sub.Filter.Criteria)
	require.NotNil(t, sub.Filter.Criteria.Clauses)
	clauses := *sub.Filter.Criteria.Clauses
	require.Len(t, clauses, 2)
	assert.Equal(t, "Area Path", *clauses[0].FieldName)
	assert.Equal(t, "UNDER", *clauses[0].Operator)
	assert.Equal(t, "AND", *clauses[1].LogicalOperator)
	assert.Equal(t, "Bug", *clauses[1].Value)

	require.NotNil(t, sub.Channel)
	assert.Equal(t, "EmailHtml", *sub.Channel.Type)
	require.NotNil(t, sub.Channel.Address)
	assert.Equal(t, "someone@example.org", *sub.Channel.Address)
	require.NotNil(t, sub.Channel.UseCustomAddress)
	assert.True(t, *sub.Channel.UseCustomAddress)
}

func TestNotificationSDKWire_RoleBasedAndArtifactFilterDecode(t *testing.T) {
	var roleBased notificationapi.ISubscriptionFilter
	require.NoError(t, json.Unmarshal([]byte(`{
      "type": "Actor", "eventType": "ms.vss-code.git-pullrequest-event",
      "inclusions": ["a", "b"], "exclusions": ["c"]}`), &roleBased))
	require.NotNil(t, roleBased.Inclusions)
	assert.Equal(t, []string{"a", "b"}, *roleBased.Inclusions)
	require.NotNil(t, roleBased.Exclusions)
	assert.Equal(t, []string{"c"}, *roleBased.Exclusions)

	var artifact notificationapi.ISubscriptionFilter
	require.NoError(t, json.Unmarshal([]byte(`{
      "type": "Artifact", "eventType": "ms.vss-work.workitem-changed-event",
      "artifactId": "42", "artifactType": "WorkItem", "artifactUri": "vstfs:///WorkItemTracking/WorkItem/42"}`), &artifact))
	require.NotNil(t, artifact.ArtifactId)
	assert.Equal(t, "42", *artifact.ArtifactId)
	assert.Equal(t, "WorkItem", *artifact.ArtifactType)
	assert.Equal(t, "vstfs:///WorkItemTracking/WorkItem/42", *artifact.ArtifactUri)
}

func TestNotificationSDKWire_CreateAndUpdateParametersEncode(t *testing.T) {
	typ, event := "Expression", "ms.vss-work.workitem-changed-event"
	field, op, value, index := "State", "=", "Active", 1
	criteria := &notificationapi.ExpressionFilterModel{
		Clauses: &[]notificationapi.ExpressionFilterClause{{FieldName: &field, Operator: &op, Value: &value, Index: &index}},
	}
	chType, address, custom := "EmailHtml", "someone@example.org", true
	inclusions := []string{"x"}
	artifactID := "7"

	filter := &notificationapi.ISubscriptionFilter{
		Type: &typ, EventType: &event, Criteria: criteria,
		Inclusions: &inclusions, ArtifactId: &artifactID,
	}
	channel := &notificationapi.ISubscriptionChannel{Type: &chType, Address: &address, UseCustomAddress: &custom}

	create, err := json.Marshal(notificationapi.NotificationSubscriptionCreateParameters{Filter: filter, Channel: channel})
	require.NoError(t, err)
	update, err := json.Marshal(notificationapi.NotificationSubscriptionUpdateParameters{Filter: filter, Channel: channel})
	require.NoError(t, err)

	for name, body := range map[string][]byte{"create": create, "update": update} {
		var wire map[string]map[string]interface{}
		require.NoError(t, json.Unmarshal(body, &wire), name)
		assert.Equal(t, "someone@example.org", wire["channel"]["address"], name)
		assert.Equal(t, true, wire["channel"]["useCustomAddress"], name)
		assert.Equal(t, "7", wire["filter"]["artifactId"], name)
		assert.Equal(t, []interface{}{"x"}, wire["filter"]["inclusions"], name)
		clauses := wire["filter"]["criteria"].(map[string]interface{})["clauses"].([]interface{})
		require.Len(t, clauses, 1, name)
		assert.Equal(t, "State", clauses[0].(map[string]interface{})["fieldName"], name)
	}
}
