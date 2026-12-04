//go:build all || resource_servicehook_webhook_tfs

package servicehook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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

var tfsTestCreated = time.Date(2026, 12, 4, 7, 30, 15, 0, time.UTC)

// tfsTestSubscription is what the service returns for a webhook subscription.
func tfsTestSubscription(eventType string, publisher, consumer map[string]string) *servicehooks.Subscription {
	id := uuid.MustParse(tfsTestSubID)
	pi := map[string]string{"projectId": tfsTestProjectID}
	for k, v := range publisher {
		pi[k] = v
	}
	ci := map[string]string{
		"url":                    "https://example.com/hook",
		"acceptUntrustedCerts":   "false",
		"resourceDetailsToSend":  "all",
		"messagesToSend":         "all",
		"detailedMessagesToSend": "all",
	}
	for k, v := range consumer {
		ci[k] = v
	}
	return &servicehooks.Subscription{
		Id:                &id,
		PublisherId:       converter.String("tfs"),
		ConsumerId:        converter.String("webHooks"),
		ConsumerActionId:  converter.String("httpRequest"),
		EventType:         &eventType,
		PublisherInputs:   &pi,
		ConsumerInputs:    &ci,
		ResourceVersion:   converter.String("latest"),
		ActionDescription: converter.String("To url: https://example.com/hook"),
		EventDescription:  converter.String("Any " + eventType),
		CreatedDate:       &azuredevops.Time{Time: tfsTestCreated},
		CreatedBy: &webapi.IdentityRef{
			Id:          converter.String("55555555-5555-5555-5555-555555555555"),
			DisplayName: converter.String("Test Creator"),
			UniqueName:  converter.String("creator@example.invalid"),
		},
	}
}

func tfsTestResource(t *testing.T) (*servicehookWebhookTfsResource, *azdosdkmocks.MockServicehooksClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)
	m := azdosdkmocks.NewMockServicehooksClient(ctrl)
	return &servicehookWebhookTfsResource{client: &client.AggregatedClient{ServiceHooksClient: m, Ctx: context.Background()}}, m
}

func tfsPlan(t *testing.T, vals map[string]tftypes.Value) tfsdk.Plan {
	t.Helper()
	return tfsdk.Plan{Schema: tfsTestSchema(t), Raw: tftypes.NewValue(tfsTestObjectType(t), vals)}
}

func tfsState(t *testing.T, vals map[string]tftypes.Value) tfsdk.State {
	t.Helper()
	return tfsdk.State{Schema: tfsTestSchema(t), Raw: tftypes.NewValue(tfsTestObjectType(t), vals)}
}

// tfsStateFromSchema is an empty state the response writes into.
func tfsEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	return tfsdk.State{Schema: tfsTestSchema(t), Raw: tftypes.NewValue(tfsTestObjectType(t), nil)}
}

func tfsStateModel(t *testing.T, s tfsdk.State) servicehookWebhookTfsModel {
	t.Helper()
	var m servicehookWebhookTfsModel
	diags := s.Get(context.Background(), &m)
	require.False(t, diags.HasError(), "state does not decode into the model: %v", diags)
	return m
}

func TestServicehookWebhookTfs_Create_StateComesFromTheWriteResponse(t *testing.T) {
	r, m := tfsTestResource(t)

	plan := tfsPlanBase(t)
	plan["business_justification"] = tfsStr("audit trail")
	plan["work_item_created"] = tfsBlock(t, "work_item_created", map[string]tftypes.Value{"links_changed": tfsBool(true), "tag": tfsStr("urgent")})

	var sent *servicehooks.Subscription
	// Only the write is expected: a GetSubscription here would be a read
	// straight after the write, which the service can answer with stale data.
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sent = args.Subscription
			return tfsTestSubscription("workitem.created",
				map[string]string{"linksChanged": "true", "tag": "urgent"},
				map[string]string{"businessJustification": "audit trail"}), nil
		},
	)

	resp := &resource.CreateResponse{State: tfsEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "true", (*sent.PublisherInputs)["linksChanged"])
	assert.Equal(t, "audit trail", (*sent.ConsumerInputs)["businessJustification"])

	got := tfsStateModel(t, resp.State)
	assert.Equal(t, tfsTestSubID, got.ID.ValueString())
	require.Len(t, got.WorkItemCreated, 1)
	assert.True(t, got.WorkItemCreated[0].LinksChanged.ValueBool(), "links_changed read back from the write response")
	assert.Equal(t, "urgent", got.WorkItemCreated[0].Tag.ValueString())
	assert.Equal(t, "audit trail", got.BusinessJustification.ValueString())
	assert.Equal(t, "To url: https://example.com/hook", got.ActionDescription.ValueString())
	assert.Equal(t, "Any workitem.created", got.EventDescription.ValueString())
	assert.Equal(t, tfsTestCreated.Format(time.RFC3339Nano), got.CreatedDate.ValueString())
	require.False(t, got.CreatedBy.IsNull())
	assert.Equal(t, "Test Creator", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
	assert.Equal(t, "55555555-5555-5555-5555-555555555555", got.CreatedBy.Attributes()["id"].(types.String).ValueString())
}

func TestServicehookWebhookTfs_Create_NestedProjectIDIsTheTopLevelOne(t *testing.T) {
	cases := []struct{ block, eventType string }{
		{"repository_created", "git.repo.created"},
		{"service_connection_created", "ms.vss-endpoint.endpoint-created"},
		{"service_connection_updated", "ms.vss-endpoint.endpoint-updated"},
	}
	for _, c := range cases {
		t.Run(c.block, func(t *testing.T) {
			r, m := tfsTestResource(t)
			plan := tfsPlanBase(t)
			// An empty block plans the nested project_id as unknown (Optional + Computed).
			plan[c.block] = tfsBlock(t, c.block, map[string]tftypes.Value{
				"project_id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			})

			var sent *servicehooks.Subscription
			m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					sent = args.Subscription
					return tfsTestSubscription(c.eventType, nil, nil), nil
				},
			)

			resp := &resource.CreateResponse{State: tfsEmptyState(t)}
			r.Create(context.Background(), resource.CreateRequest{Plan: tfsPlan(t, plan)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			assert.Equal(t, tfsTestProjectID, (*sent.PublisherInputs)["projectId"])
			assert.NotContains(t, *sent.PublisherInputs, "project", "the event declares no such input")

			got := tfsStateModel(t, resp.State)
			var nested types.String
			switch c.block {
			case "repository_created":
				require.Len(t, got.RepositoryCreated, 1)
				nested = got.RepositoryCreated[0].ProjectID
			case "service_connection_created":
				require.Len(t, got.ServiceConnectionCreated, 1)
				nested = got.ServiceConnectionCreated[0].ProjectID
			case "service_connection_updated":
				require.Len(t, got.ServiceConnectionUpdated, 1)
				nested = got.ServiceConnectionUpdated[0].ProjectID
			}
			assert.False(t, nested.IsUnknown())
			assert.Equal(t, tfsTestProjectID, nested.ValueString(), "nested project_id mirrors the top-level project")
		})
	}
}

func TestServicehookWebhookTfs_Create_LinksChangedFalseSurvivesAMissingKey(t *testing.T) {
	// The service may drop a boolean input set to false: the configured false
	// must still be the state, otherwise apply is "inconsistent".
	r, m := tfsTestResource(t)
	plan := tfsPlanBase(t)
	plan["work_item_updated"] = tfsBlock(t, "work_item_updated", map[string]tftypes.Value{"links_changed": tfsBool(false)})
	m.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(tfsTestSubscription("workitem.updated", nil, nil), nil)

	resp := &resource.CreateResponse{State: tfsEmptyState(t)}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsPlan(t, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := tfsStateModel(t, resp.State)
	require.Len(t, got.WorkItemUpdated, 1)
	assert.False(t, got.WorkItemUpdated[0].LinksChanged.IsNull())
	assert.False(t, got.WorkItemUpdated[0].LinksChanged.ValueBool())
}

func tfsPriorState(t *testing.T) map[string]tftypes.Value {
	t.Helper()
	vals := tfsPlanBase(t)
	vals["id"] = tfsStr(tfsTestSubID)
	vals["action_description"] = tfsStr("old action")
	vals["event_description"] = tfsStr("old event")
	vals["created_date"] = tfsStr(tfsTestCreated.Format(time.RFC3339Nano))
	typ := tfsTestObjectType(t).AttributeTypes["created_by"].(tftypes.Object)
	cb := tfsNullValues(typ)
	cb["id"] = tfsStr("55555555-5555-5555-5555-555555555555")
	vals["created_by"] = tftypes.NewValue(typ, cb)
	vals["git_push"] = tfsBlock(t, "git_push", nil)
	return vals
}

func TestServicehookWebhookTfs_Update_StateComesFromTheWriteResponseNotARead(t *testing.T) {
	r, m := tfsTestResource(t)

	plan := tfsPriorState(t)
	plan["url"] = tfsStr("https://example.com/renamed")
	plan["action_description"] = tfsStr("To url: https://example.com/renamed")
	plan["business_justification"] = tfsStr("changed")

	// No GetSubscription expectation: the stale read after a write is the
	// failure being guarded (an unexpected call fails the test).
	// The response carries the subscriber: a missing one is read separately
	// (see the server fields tests).
	replaced := tfsTestSubscription("git.push",
		nil,
		map[string]string{"url": "https://example.com/renamed", "businessJustification": "changed"})
	replaced.Subscriber = &webapi.IdentityRef{Id: converter.String("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")}
	m.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(replaced, nil)

	resp := &resource.UpdateResponse{State: tfsState(t, tfsPriorState(t))}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsPlan(t, plan), State: tfsState(t, tfsPriorState(t))}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	got := tfsStateModel(t, resp.State)
	assert.Equal(t, "https://example.com/renamed", got.URL.ValueString())
	assert.Equal(t, "changed", got.BusinessJustification.ValueString())
	assert.Equal(t, "Any git.push", got.EventDescription.ValueString(), "server-rendered descriptions come from the write response")
}

func TestServicehookWebhookTfs_Read(t *testing.T) {
	t.Run("password and nothing-configured-after-import", func(t *testing.T) {
		r, m := tfsTestResource(t)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(tfsTestSubscription("git.push", nil, nil), nil)

		// Imported: only the id is known.
		vals := tfsNullValues(tfsTestObjectType(t))
		vals["id"] = tfsStr(tfsTestSubID)
		resp := &resource.ReadResponse{State: tfsState(t, vals)}
		r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		got := tfsStateModel(t, resp.State)
		assert.Equal(t, "", got.BasicAuthPassword.ValueString(), "an imported password is the default, not null, so the first plan is empty")
		assert.False(t, got.BasicAuthPassword.IsNull())
		assert.Equal(t, "", got.BasicAuthUsername.ValueString())
		assert.True(t, got.HttpHeaders.IsNull())
		assert.Equal(t, "Test Creator", got.CreatedBy.Attributes()["display_name"].(types.String).ValueString())
		assert.Equal(t, tfsTestProjectID, got.ProjectID.ValueString())
	})

	t.Run("saved password survives and removed values are cleared", func(t *testing.T) {
		r, m := tfsTestResource(t)
		// The service has no username and no headers any more.
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(tfsTestSubscription("git.push", nil, nil), nil)

		vals := tfsPriorState(t)
		vals["basic_auth_username"] = tfsStr("olduser")
		vals["basic_auth_password"] = tfsStr("s3cret")
		vals["http_headers"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"X-Old": tfsStr("1")})
		resp := &resource.ReadResponse{State: tfsState(t, vals)}
		r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		got := tfsStateModel(t, resp.State)
		assert.Equal(t, "s3cret", got.BasicAuthPassword.ValueString(), "the service never returns the password")
		assert.Equal(t, "", got.BasicAuthUsername.ValueString(), "a username removed outside Terraform is drift")
		assert.True(t, got.HttpHeaders.IsNull(), "headers removed outside Terraform are drift")
	})

	t.Run("header values are not trimmed", func(t *testing.T) {
		r, m := tfsTestResource(t)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			tfsTestSubscription("git.push", nil, map[string]string{"httpHeaders": "X-A: spaced \nX-B:plain"}), nil,
		)
		vals := tfsPriorState(t)
		resp := &resource.ReadResponse{State: tfsState(t, vals)}
		r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		got := tfsStateModel(t, resp.State)
		headers := map[string]string{}
		require.False(t, got.HttpHeaders.ElementsAs(context.Background(), &headers, false).HasError())
		assert.Equal(t, map[string]string{"X-A": " spaced ", "X-B": "plain"}, headers)
	})

	t.Run("404 removes the resource", func(t *testing.T) {
		r, m := tfsTestResource(t)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
		vals := tfsPriorState(t)
		resp := &resource.ReadResponse{State: tfsState(t, vals)}
		r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull(), "state removed")
	})

	t.Run("other errors are returned", func(t *testing.T) {
		r, m := tfsTestResource(t)
		m.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		vals := tfsPriorState(t)
		resp := &resource.ReadResponse{State: tfsState(t, vals)}
		r.Read(context.Background(), resource.ReadRequest{State: tfsState(t, vals)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}
