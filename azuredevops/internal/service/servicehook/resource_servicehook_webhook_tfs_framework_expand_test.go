//go:build all || resource_servicehook_webhook_tfs

package servicehook

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tfsExpandBase() servicehookWebhookTfsModel {
	return servicehookWebhookTfsModel{
		ProjectID:              types.StringValue(tfsTestProjectID),
		URL:                    types.StringValue("https://example.com/hook"),
		AcceptUntrustedCerts:   types.BoolValue(false),
		BasicAuthUsername:      types.StringValue(""),
		BasicAuthPassword:      types.StringValue(""),
		HttpHeaders:            types.MapNull(types.StringType),
		ResourceDetailsToSend:  types.StringValue("all"),
		MessagesToSend:         types.StringValue("all"),
		DetailedMessagesToSend: types.StringValue("all"),
		ResourceVersion:        types.StringValue("latest"),
		BusinessJustification:  types.StringNull(),
	}
}

func TestServicehookWebhookTfs_Expand_LinksChanged(t *testing.T) {
	r := &servicehookWebhookTfsResource{}
	for _, tc := range []struct {
		name  string
		links types.Bool
		want  string // "" = key absent
	}{
		{"true", types.BoolValue(true), "true"},
		{"false", types.BoolValue(false), "false"},
		{"unset", types.BoolNull(), ""},
	} {
		t.Run("work_item_created/"+tc.name, func(t *testing.T) {
			m := tfsExpandBase()
			m.WorkItemCreated = []workItemCreatedModel{{LinksChanged: tc.links}}
			sub, err := r.expandModel(context.Background(), m)
			require.NoError(t, err)
			assert.Equal(t, "workitem.created", *sub.EventType)
			got, present := (*sub.PublisherInputs)["linksChanged"]
			assert.Equal(t, tc.want != "", present)
			assert.Equal(t, tc.want, got)
		})
		t.Run("work_item_updated/"+tc.name, func(t *testing.T) {
			m := tfsExpandBase()
			m.WorkItemUpdated = []workItemUpdatedModel{{LinksChanged: tc.links}}
			sub, err := r.expandModel(context.Background(), m)
			require.NoError(t, err)
			assert.Equal(t, "workitem.updated", *sub.EventType)
			got, present := (*sub.PublisherInputs)["linksChanged"]
			assert.Equal(t, tc.want != "", present)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestServicehookWebhookTfs_Expand_NestedProjectIDNeverReachesThePublisherInputs(t *testing.T) {
	r := &servicehookWebhookTfsResource{}
	nested := types.StringValue(tfsTestOtherID)
	models := map[string]servicehookWebhookTfsModel{}
	for name, mutate := range map[string]func(*servicehookWebhookTfsModel){
		"repository_created": func(m *servicehookWebhookTfsModel) {
			m.RepositoryCreated = []repositoryCreatedModel{{ProjectID: nested}}
		},
		"service_connection_created": func(m *servicehookWebhookTfsModel) {
			m.ServiceConnectionCreated = []serviceConnectionCreatedModel{{ProjectID: nested}}
		},
		"service_connection_updated": func(m *servicehookWebhookTfsModel) {
			m.ServiceConnectionUpdated = []serviceConnectionUpdatedModel{{ProjectID: nested}}
		},
	} {
		m := tfsExpandBase()
		mutate(&m)
		models[name] = m
	}
	for name, m := range models {
		t.Run(name, func(t *testing.T) {
			sub, err := r.expandModel(context.Background(), m)
			require.NoError(t, err)
			assert.Equal(t, tfsTestProjectID, (*sub.PublisherInputs)["projectId"], "the top-level project is the only project filter")
			assert.NotContains(t, *sub.PublisherInputs, "project")
		})
	}
}

func TestServicehookWebhookTfs_Expand_BusinessJustification(t *testing.T) {
	r := &servicehookWebhookTfsResource{}
	m := tfsExpandBase()
	m.GitPush = []gitPushModel{{}}
	sub, err := r.expandModel(context.Background(), m)
	require.NoError(t, err)
	assert.NotContains(t, *sub.ConsumerInputs, "businessJustification")

	m.BusinessJustification = types.StringValue("audit trail")
	sub, err = r.expandModel(context.Background(), m)
	require.NoError(t, err)
	assert.Equal(t, "audit trail", (*sub.ConsumerInputs)["businessJustification"])
}
