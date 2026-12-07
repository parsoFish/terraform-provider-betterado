//go:build all || data_notification_subscription

package notification

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestFlattenNotificationSubscriptionData verifies that flattenNotificationSubscriptionData
// correctly maps all fields from the API response to the data source model.
func TestFlattenNotificationSubscriptionData(t *testing.T) {
	projectID := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	subID := "sub-ds-001"
	channelType := "ServiceHooks"
	filterType := "Expression"
	eventType := "ms.vss-work.workitem-changed-event"
	subscriberID := "user-descriptor-ds-001"
	status := notificationapi.SubscriptionStatus("enabled")
	scopeType := "project"

	sub := &notificationapi.NotificationSubscription{
		Id: &subID,
		Channel: &notificationapi.ISubscriptionChannel{
			Type: &channelType,
		},
		Filter: &notificationapi.ISubscriptionFilter{
			EventType: &eventType,
			Type:      &filterType,
		},
		Subscriber: &webapi.IdentityRef{
			Id: &subscriberID,
		},
		Scope: &notificationapi.SubscriptionScope{
			Id:   &projectID,
			Type: &scopeType,
		},
		Status: &status,
	}

	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(sub, &model)

	assert.Equal(t, subID, model.ID.ValueString(),
		"id must be flattened from subscription.Id")
	assert.Equal(t, channelType, model.ChannelType.ValueString(),
		"channel_type must be flattened from channel.Type")
	assert.Equal(t, filterType, model.FilterType.ValueString(),
		"filter_type must be flattened from filter.Type")
	assert.Equal(t, eventType, model.SubscriptionType.ValueString(),
		"subscription_type must be flattened from filter.EventType")
	assert.Equal(t, subscriberID, model.SubscriberID.ValueString(),
		"subscriber_id must be flattened from subscriber.Id")
	assert.Equal(t, projectID.String(), model.ProjectID.ValueString(),
		"project_id must be flattened from scope.Id")
	assert.Equal(t, "enabled", model.Status.ValueString(),
		"status must be flattened from subscription.Status")
	// The service reports neither a channel address nor filter criteria here, so both are null
	// rather than a misleading empty string.
	assert.True(t, model.ChannelAddress.IsNull(), "channel_address is null when the service reports none")
	assert.True(t, model.FilterCriteria.IsNull(), "filter_criteria is null when the service reports none")
}

// TestFlattenNotificationSubscriptionData_NilSubscription verifies that
// flattenNotificationSubscriptionData is a no-op when sub is nil.
func TestFlattenNotificationSubscriptionData_NilSubscription(t *testing.T) {
	var model notificationSubscriptionDataModel
	model.ID = types.StringValue("existing-id")
	flattenNotificationSubscriptionData(nil, &model)
	// Model must be unchanged.
	assert.Equal(t, "existing-id", model.ID.ValueString(),
		"model must be unchanged when subscription is nil")
}

// TestFlattenNotificationSubscriptionData_PartialFields verifies that
// flattenNotificationSubscriptionData handles nil sub-fields gracefully.
func TestFlattenNotificationSubscriptionData_PartialFields(t *testing.T) {
	sub := &notificationapi.NotificationSubscription{
		// No Id, Channel, Filter, Subscriber, or Scope — only Status set
	}
	var model notificationSubscriptionDataModel
	flattenNotificationSubscriptionData(sub, &model)
	// No panic; all fields should remain unset (zero) or defaulted.
	assert.True(t, model.ID.IsNull() || model.ID.ValueString() == "",
		"id should be empty or null when sub.Id is nil")
}

// notificationDataSourceSchemaType returns the tftypes.Object type that matches
// the notificationSubscriptionDataSource schema, keyed by attribute name.
func notificationDataSourceSchemaType() tftypes.Object {
	return tftypes.Object{
		AttributeTypes: map[string]tftypes.Type{
			"id":                tftypes.String,
			"project_id":        tftypes.String,
			"subscription_type": tftypes.String,
			"subscriber_id":     tftypes.String,
			"channel_type":      tftypes.String,
			"channel_address":   tftypes.String,
			"filter_type":       tftypes.String,
			"filter_criteria":   tftypes.String,
			"status":            tftypes.String,

			"status_message":                        tftypes.String,
			"flags":                                 tftypes.String,
			"permissions":                           tftypes.String,
			"modified_date":                         tftypes.String,
			"scope_name":                            tftypes.String,
			"extended_properties":                   tftypes.Map{ElementType: tftypes.String},
			"subscriber_descriptor":                 tftypes.String,
			"subscriber_display_name":               tftypes.String,
			"last_modified_by_id":                   tftypes.String,
			"last_modified_by_display_name":         tftypes.String,
			"last_modified_by_descriptor":           tftypes.String,
			"last_modified_by_is_deleted_in_origin": tftypes.Bool,
			"subscriber_is_deleted_in_origin":       tftypes.Bool,
			"user_settings":                         tftypes.Object{AttributeTypes: map[string]tftypes.Type{"opted_out": tftypes.Bool}},

			"query_flags":            tftypes.Set{ElementType: tftypes.String},
			"filter_clause":          tftypes.List{ElementType: notifSubTestClauseTFType},
			"filter_group":           tftypes.List{ElementType: notifSubTestGroupTFType},
			"filter_max_group_level": tftypes.Number,
			"filter_inclusions":      tftypes.Set{ElementType: tftypes.String},
			"filter_exclusions":      tftypes.Set{ElementType: tftypes.String},
			"filter_artifact_id":     tftypes.String,
			"filter_artifact_type":   tftypes.String,
			"filter_artifact_uri":    tftypes.String,
		},
	}
}

var notifSubTestClauseTFType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"field_name": tftypes.String, "value": tftypes.String, "operator": tftypes.String,
	"index": tftypes.Number, "logical_operator": tftypes.String,
}}

var notifSubTestGroupTFType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
	"start": tftypes.Number, "end": tftypes.Number, "level": tftypes.Number,
}}

// notificationDataSourceConfigRaw builds a tftypes.Value representing the config
// passed to the datasource Read() method, with only the subscription ID populated.
func notificationDataSourceConfigRaw(subID string) tftypes.Value {
	objType := notificationDataSourceSchemaType()
	return tftypes.NewValue(objType, map[string]tftypes.Value{
		"id":                tftypes.NewValue(tftypes.String, subID),
		"project_id":        tftypes.NewValue(tftypes.String, nil),
		"subscription_type": tftypes.NewValue(tftypes.String, nil),
		"subscriber_id":     tftypes.NewValue(tftypes.String, nil),
		"channel_type":      tftypes.NewValue(tftypes.String, nil),
		"channel_address":   tftypes.NewValue(tftypes.String, nil),
		"filter_type":       tftypes.NewValue(tftypes.String, nil),
		"filter_criteria":   tftypes.NewValue(tftypes.String, nil),
		"status":            tftypes.NewValue(tftypes.String, nil),

		"status_message":                        tftypes.NewValue(tftypes.String, nil),
		"flags":                                 tftypes.NewValue(tftypes.String, nil),
		"permissions":                           tftypes.NewValue(tftypes.String, nil),
		"modified_date":                         tftypes.NewValue(tftypes.String, nil),
		"scope_name":                            tftypes.NewValue(tftypes.String, nil),
		"extended_properties":                   tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, nil),
		"subscriber_descriptor":                 tftypes.NewValue(tftypes.String, nil),
		"subscriber_display_name":               tftypes.NewValue(tftypes.String, nil),
		"last_modified_by_id":                   tftypes.NewValue(tftypes.String, nil),
		"last_modified_by_display_name":         tftypes.NewValue(tftypes.String, nil),
		"last_modified_by_descriptor":           tftypes.NewValue(tftypes.String, nil),
		"last_modified_by_is_deleted_in_origin": tftypes.NewValue(tftypes.Bool, nil),
		"subscriber_is_deleted_in_origin":       tftypes.NewValue(tftypes.Bool, nil),
		"user_settings":                         tftypes.NewValue(objType.AttributeTypes["user_settings"], nil),

		"query_flags":            tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
		"filter_clause":          tftypes.NewValue(tftypes.List{ElementType: notifSubTestClauseTFType}, nil),
		"filter_group":           tftypes.NewValue(tftypes.List{ElementType: notifSubTestGroupTFType}, nil),
		"filter_max_group_level": tftypes.NewValue(tftypes.Number, nil),
		"filter_inclusions":      tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
		"filter_exclusions":      tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, nil),
		"filter_artifact_id":     tftypes.NewValue(tftypes.String, nil),
		"filter_artifact_type":   tftypes.NewValue(tftypes.String, nil),
		"filter_artifact_uri":    tftypes.NewValue(tftypes.String, nil),
	})
}

// TestDataSource_404NotFound verifies that when the ADO API returns HTTP 404
// for a GetSubscription call, the datasource Read() returns an error diagnostic
// instead of an empty result.
func TestDataSource_404NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	ctx := context.Background()
	subID := "sub-missing-001"
	statusCode := http.StatusNotFound
	notFoundErr := azuredevops.WrappedError{
		StatusCode: &statusCode,
	}

	// Confirm that utils.ResponseWasNotFound detects the 404 correctly.
	assert.True(t, utils.ResponseWasNotFound(notFoundErr),
		"utils.ResponseWasNotFound must return true for HTTP 404")

	// Wire mock to return 404 for GetSubscription.
	mockClient := azdosdkmocks.NewMockNotificationClient(ctrl)
	mockClient.EXPECT().
		GetSubscription(gomock.Any(), notificationapi.GetSubscriptionArgs{
			SubscriptionId: &subID,
		}).
		Return(nil, notFoundErr).
		Times(1)

	// Build the datasource instance and inject the mock client via AggregatedClient.
	ds := &notificationSubscriptionDataSource{
		client: &client.AggregatedClient{
			NotificationClient: mockClient,
			Ctx:                ctx,
		},
	}

	// Obtain the framework schema from the datasource itself.
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	fwSchema := schemaResp.Schema

	// Build the config raw value (subscription ID required, rest null).
	rawVal := notificationDataSourceConfigRaw(subID)

	readReq := datasource.ReadRequest{
		Config: tfsdk.Config{
			Raw:    rawVal,
			Schema: fwSchema,
		},
	}
	// Pre-populate state with the same raw value so RemoveResource has something to nil.
	readResp := datasource.ReadResponse{
		State: tfsdk.State{
			Raw:    rawVal.Copy(),
			Schema: fwSchema,
		},
	}

	// Drive Read() directly — this exercises the 404 branch in Read().
	ds.Read(ctx, readReq, &readResp)

	// A data source that finds nothing is an error: it must not yield an empty state.
	require.True(t, readResp.Diagnostics.HasError(),
		"Read must return an error diagnostic on 404, not silently remove the data source")
	assert.Contains(t, readResp.Diagnostics.Errors()[0].Summary(), "not found")
	assert.False(t, readResp.State.Raw.IsNull(), "a 404 must not turn the state into an empty result")
}

// notifSubTestNotFound is the error the service answers a missing subscription with.
func notifSubTestNotFound() error {
	statusCode := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &statusCode}
}
