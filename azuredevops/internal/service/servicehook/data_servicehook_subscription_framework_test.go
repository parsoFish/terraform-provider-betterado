//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type subscriptionDataFixture struct {
	d       *servicehookSubscriptionDataSource
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newSubscriptionDataFixture(t *testing.T) subscriptionDataFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	return subscriptionDataFixture{
		d: &servicehookSubscriptionDataSource{client: &client.AggregatedClient{
			ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background(),
		}},
		org: org, release: release,
	}
}

func (f subscriptionDataFixture) read(t *testing.T, id string) *datasource.ReadResponse {
	t.Helper()
	var sch datasource.SchemaResponse
	f.d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError(), "%v", sch.Diagnostics)

	objType := sch.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	values["id"] = tftypes.NewValue(tftypes.String, id)
	config := tfsdk.Config{Schema: sch.Schema, Raw: tftypes.NewValue(objType, values)}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objType, nil)}}
	f.d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	return resp
}

func TestUnitServicehookSubscriptionDataSource_Schema(t *testing.T) {
	d := NewServicehookSubscriptionDataSource()
	var sch datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &sch)
	require.False(t, sch.Diagnostics.HasError())

	assert.True(t, sch.Schema.Attributes["id"].IsRequired())
	for name, a := range sch.Schema.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
		if name != "id" {
			assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is computed only", name)
		}
	}
	_, hasSecret := sch.Schema.Attributes["sensitive_consumer_inputs"]
	assert.False(t, hasSecret, "the data source exposes no secret inputs")

	var meta datasource.MetadataResponse
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_servicehook_subscription", meta.TypeName)
}

func TestUnitServicehookSubscriptionDataSource_Read(t *testing.T) {
	id := uuid.MustParse(testSubscriptionID)

	t.Run("found on the organisation host", func(t *testing.T) {
		f := newSubscriptionDataFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), servicehooks.GetSubscriptionArgs{SubscriptionId: &id}).Return(
			apiSubscription("tfs", "git.push", map[string]string{"url": "https://hook", "messagesToSend": "all"}, map[string]string{"projectId": "p"}), nil,
		)

		resp := f.read(t, testSubscriptionID)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got dataSubscriptionModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, testSubscriptionID, got.ID.ValueString())
		assert.Equal(t, "tfs", got.PublisherID.ValueString())
		assert.Equal(t, "git.push", got.EventType.ValueString())
		assert.Equal(t, "webHooks", got.ConsumerID.ValueString())
		assert.Equal(t, "httpRequest", got.ConsumerActionID.ValueString())
		assert.Equal(t, "enabled", got.Status.ValueString())
		assert.Equal(t, map[string]string{"url": "https://hook", "messagesToSend": "all"}, goMap(t, got.ConsumerInputs), "the data source returns every input")
		assert.Equal(t, map[string]string{"projectId": "p"}, goMap(t, got.PublisherInputs))
		assert.True(t, got.ResourceVersion.IsNull(), "a version the service did not return is null, not unknown")
	})

	t.Run("falls back to the release host on a 404", func(t *testing.T) {
		f := newSubscriptionDataFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			apiSubscription("rm", "ms.vss-release.release-created-event", map[string]string{"url": "u"}, map[string]string{}), nil,
		)

		resp := f.read(t, testSubscriptionID)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got dataSubscriptionModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "rm", got.PublisherID.ValueString())
		assert.True(t, got.PublisherInputs.IsNull() || len(got.PublisherInputs.Elements()) == 0)
	})

	t.Run("not found anywhere is an error", func(t *testing.T) {
		f := newSubscriptionDataFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		resp := f.read(t, testSubscriptionID)
		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("another error is returned as it is", func(t *testing.T) {
		f := newSubscriptionDataFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		resp := f.read(t, testSubscriptionID)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "503")
	})

	t.Run("a malformed id is rejected before any call", func(t *testing.T) {
		f := newSubscriptionDataFixture(t)
		resp := f.read(t, "nope")
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookSubscriptionDataSource_Configure(t *testing.T) {
	d := NewServicehookSubscriptionDataSource().(*servicehookSubscriptionDataSource)

	resp := &datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, resp)
	assert.False(t, resp.Diagnostics.HasError())

	resp = &datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 42}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	resp = &datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: agg}, resp)
	assert.Same(t, agg, d.client)
}

// consumer_inputs holds webhook addresses and headers the service returns in clear text, even when they
// are credentials, so every one of them is Sensitive (rule 5 of AGENTS.md): the data source for one
// subscription, the filter and the nested attribute of the list.
func TestUnitServicehookSubscriptionDataSources_ConsumerInputsAreSensitive(t *testing.T) {
	ctx := context.Background()
	var one datasource.SchemaResponse
	NewServicehookSubscriptionDataSource().Schema(ctx, datasource.SchemaRequest{}, &one)
	assert.True(t, one.Schema.Attributes["consumer_inputs"].IsSensitive(), "betterado_servicehook_subscription")

	var many datasource.SchemaResponse
	NewServicehookSubscriptionsDataSource().Schema(ctx, datasource.SchemaRequest{}, &many)
	assert.True(t, many.Schema.Attributes["consumer_inputs"].IsSensitive(), "the filter of betterado_servicehook_subscriptions")
	list, ok := many.Schema.Attributes["subscriptions"].(schema.ListNestedAttribute)
	require.True(t, ok)
	assert.True(t, list.NestedObject.Attributes["consumer_inputs"].IsSensitive(), "the subscriptions of betterado_servicehook_subscriptions")
	assert.Contains(t, list.NestedObject.Attributes["consumer_inputs"].GetDescription(), "does not class as secret")
}
