//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const testSubscriptionID = "5c1b3a52-6d7e-4f3a-9b1c-0a1b2c3d4e5f"

func strMap(t *testing.T, m map[string]string) types.Map {
	t.Helper()
	if m == nil {
		return types.MapNull(types.StringType)
	}
	v, diags := types.MapValueFrom(context.Background(), types.StringType, m)
	require.False(t, diags.HasError(), "%v", diags)
	return v
}

func goMap(t *testing.T, m types.Map) map[string]string {
	t.Helper()
	if m.IsNull() {
		return nil
	}
	out := map[string]string{}
	require.False(t, m.ElementsAs(context.Background(), &out, false).HasError())
	return out
}

func notFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("subscription not found")}
}

func apiSubscription(publisher, eventType string, consumerInputs, publisherInputs map[string]string) *servicehooks.Subscription {
	id := uuid.MustParse(testSubscriptionID)
	status := servicehooks.SubscriptionStatusValues.Enabled
	return &servicehooks.Subscription{
		Id:                &id,
		PublisherId:       converter.String(publisher),
		EventType:         converter.String(eventType),
		ConsumerId:        converter.String("webHooks"),
		ConsumerActionId:  converter.String("httpRequest"),
		ConsumerInputs:    &consumerInputs,
		PublisherInputs:   &publisherInputs,
		Status:            &status,
		EventDescription:  converter.String("Any branch"),
		ActionDescription: converter.String("To host example.com"),
	}
}

type subscriptionFixture struct {
	r       *servicehookSubscriptionResource
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newSubscriptionFixture(t *testing.T) subscriptionFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	return subscriptionFixture{
		r: &servicehookSubscriptionResource{client: &client.AggregatedClient{
			ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background(),
		}},
		org: org, release: release,
	}
}

func subscriptionSchemaOf(t *testing.T, r *servicehookSubscriptionResource) resource.SchemaResponse {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func subscriptionPlan(t *testing.T, r *servicehookSubscriptionResource, m subscriptionModel) tfsdk.Plan {
	t.Helper()
	s := subscriptionSchemaOf(t, r).Schema
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, p.Set(context.Background(), &m).HasError())
	return p
}

func subscriptionState(t *testing.T, r *servicehookSubscriptionResource, m subscriptionModel) tfsdk.State {
	t.Helper()
	s := subscriptionSchemaOf(t, r).Schema
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st
}

func emptySubscriptionState(t *testing.T, r *servicehookSubscriptionResource) tfsdk.State {
	t.Helper()
	s := subscriptionSchemaOf(t, r).Schema
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// plannedSubscription is a plan: configured attributes set, computed ones unknown.
func plannedSubscription(t *testing.T, publisher, eventType string, publisherInputs, consumerInputs, secrets map[string]string) subscriptionModel {
	t.Helper()
	return subscriptionModel{
		ID:                      types.StringUnknown(),
		PublisherID:             types.StringValue(publisher),
		EventType:               types.StringValue(eventType),
		ConsumerID:              types.StringValue("webHooks"),
		ConsumerActionID:        types.StringValue("httpRequest"),
		PublisherInputs:         strMap(t, publisherInputs),
		ConsumerInputs:          strMap(t, consumerInputs),
		SensitiveConsumerInputs: strMap(t, secrets),
		Status:                  types.StringUnknown(),
		ResourceVersion:         types.StringUnknown(),
		EventDescription:        types.StringUnknown(),
		ActionDescription:       types.StringUnknown(),
	}
}

// storedSubscription is a subscription as it sits in state after a create.
func storedSubscription(t *testing.T, publisher, eventType string, publisherInputs, consumerInputs, secrets map[string]string) subscriptionModel {
	t.Helper()
	m := plannedSubscription(t, publisher, eventType, publisherInputs, consumerInputs, secrets)
	m.ID = types.StringValue(testSubscriptionID)
	m.Status = types.StringValue("enabled")
	m.ResourceVersion = types.StringNull()
	m.EventDescription = types.StringValue("Any branch")
	m.ActionDescription = types.StringValue("To host example.com")
	return m
}

func TestUnitServicehookSubscription_Schema(t *testing.T) {
	r := NewServicehookSubscriptionResource().(*servicehookSubscriptionResource)
	s := subscriptionSchemaOf(t, r).Schema

	for _, name := range []string{"publisher_id", "event_type", "consumer_id", "consumer_action_id"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsRequired(), "%s is required", name)
	}
	for _, name := range []string{"publisher_inputs", "consumer_inputs", "sensitive_consumer_inputs"} {
		a := s.Attributes[name]
		assert.True(t, a.IsOptional(), "%s is optional", name)
		assert.False(t, a.IsComputed(), "%s is not computed: only configured keys are tracked", name)
	}
	assert.True(t, s.Attributes["sensitive_consumer_inputs"].IsSensitive())
	assert.False(t, s.Attributes["consumer_inputs"].IsSensitive())
	for _, name := range []string{"status", "resource_version"} {
		assert.True(t, s.Attributes[name].IsOptional() && s.Attributes[name].IsComputed(), "%s is optional and computed", name)
	}
	for _, name := range []string{"id", "event_description", "action_description"} {
		assert.True(t, s.Attributes[name].IsComputed() && !s.Attributes[name].IsOptional(), "%s is computed only", name)
	}
	for name, a := range s.Attributes {
		assert.NotEmpty(t, a.GetDescription(), "attribute %q needs a description", name)
	}
}

func TestUnitServicehookSubscription_ValidateConfig_RejectsInputSetTwice(t *testing.T) {
	r := NewServicehookSubscriptionResource().(*servicehookSubscriptionResource)
	s := subscriptionSchemaOf(t, r).Schema

	config := func(plain, secret map[string]string) tfsdk.Config {
		m := plannedSubscription(t, "tfs", "git.push", nil, plain, secret)
		m.ID, m.Status, m.ResourceVersion = types.StringNull(), types.StringNull(), types.StringNull()
		m.EventDescription, m.ActionDescription = types.StringNull(), types.StringNull()
		st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
		require.False(t, st.Set(context.Background(), &m).HasError())
		return tfsdk.Config{Schema: s, Raw: st.Raw}
	}

	resp := &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config(map[string]string{"url": "u", "basicAuthPassword": "x"}, map[string]string{"basicAuthPassword": "y"})}, resp)
	assert.True(t, resp.Diagnostics.HasError(), "a key in both maps must be rejected")

	resp = &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config(map[string]string{"url": "u"}, map[string]string{"basicAuthPassword": "y"})}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "disjoint maps are accepted: %v", resp.Diagnostics)

	resp = &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config(map[string]string{"url": "u"}, nil)}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "no secret inputs is accepted: %v", resp.Diagnostics)
}

func TestUnitServicehookSubscription_Expand(t *testing.T) {
	ctx := context.Background()

	t.Run("merges secret inputs into consumer inputs and omits unset status", func(t *testing.T) {
		m := plannedSubscription(t, "tfs", "git.push", map[string]string{"projectId": "p"}, map[string]string{"url": "u"}, map[string]string{"basicAuthPassword": "s"})
		sub, diags := expandSubscription(ctx, m)
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, "tfs", *sub.PublisherId)
		assert.Equal(t, "git.push", *sub.EventType)
		assert.Equal(t, "webHooks", *sub.ConsumerId)
		assert.Equal(t, "httpRequest", *sub.ConsumerActionId)
		assert.Equal(t, map[string]string{"projectId": "p"}, *sub.PublisherInputs)
		assert.Equal(t, map[string]string{"url": "u", "basicAuthPassword": "s"}, *sub.ConsumerInputs)
		assert.Nil(t, sub.Status, "an unknown status is left to the service")
		assert.Nil(t, sub.ResourceVersion, "an unknown resource version is left to the service")
		assert.Nil(t, sub.Id, "an unknown id is not sent")
	})

	t.Run("sends status, resource version and id when known", func(t *testing.T) {
		m := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)
		m.Status = types.StringValue("disabledByUser")
		m.ResourceVersion = types.StringValue("1.0-preview.1")
		sub, diags := expandSubscription(ctx, m)
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, servicehooks.SubscriptionStatusValues.DisabledByUser, *sub.Status)
		assert.Equal(t, "1.0-preview.1", *sub.ResourceVersion)
		assert.Equal(t, testSubscriptionID, sub.Id.String())
		require.NotNil(t, sub.PublisherInputs, "publisher inputs are an empty object, not absent")
		assert.Empty(t, *sub.PublisherInputs)
	})

	t.Run("rejects an id that is not a uuid", func(t *testing.T) {
		m := storedSubscription(t, "tfs", "git.push", nil, nil, nil)
		m.ID = types.StringValue("nope")
		_, diags := expandSubscription(ctx, m)
		assert.True(t, diags.HasError())
	})
}

func TestUnitServicehookSubscription_NarrowInputs(t *testing.T) {
	ctx := context.Background()
	returned := map[string]string{"url": "https://x", "resourceDetailsToSend": "all", "basicAuthPassword": "", "other": "v"}

	t.Run("a configured map keeps its own keys only", func(t *testing.T) {
		got, diags := narrowInputs(ctx, &returned, strMap(t, map[string]string{"url": "old", "missing": "x"}), false)
		require.False(t, diags.HasError())
		assert.Equal(t, map[string]string{"url": "https://x"}, goMap(t, got), "server defaults are not read back, a key the service dropped is dropped, the value is the service's")
	})

	t.Run("an unset map stays null when the service adds defaults", func(t *testing.T) {
		got, _ := narrowInputs(ctx, &returned, types.MapNull(types.StringType), false)
		assert.True(t, got.IsNull())
		got, _ = narrowInputs(ctx, &returned, types.MapUnknown(types.StringType), false)
		assert.True(t, got.IsNull(), "an unknown plan value must not reach state")
	})

	t.Run("an explicitly empty map stays an empty map", func(t *testing.T) {
		got, _ := narrowInputs(ctx, &returned, strMap(t, map[string]string{}), false)
		assert.False(t, got.IsNull())
		assert.Empty(t, goMap(t, got))
	})

	t.Run("import keeps every returned input that has a value", func(t *testing.T) {
		got, _ := narrowInputs(ctx, &returned, types.MapNull(types.StringType), true)
		assert.Equal(t, map[string]string{"url": "https://x", "resourceDetailsToSend": "all", "other": "v"}, goMap(t, got))
	})

	t.Run("nothing returned and nothing configured is null", func(t *testing.T) {
		got, _ := narrowInputs(ctx, nil, types.MapNull(types.StringType), true)
		assert.True(t, got.IsNull())
	})
}

func TestUnitServicehookSubscription_HostSelection(t *testing.T) {
	f := newSubscriptionFixture(t)
	for _, p := range []string{"rm", "azurecontainerregistry", "dockerhub"} {
		c, err := hooksClientFor(f.r.client, p)
		require.NoError(t, err)
		assert.Same(t, f.release, c, "%s is served by the release host", p)
	}
	for _, p := range []string{"tfs", "pipelines", "distributedtask", "github", "bitbucket", "jenkins", ""} {
		c, err := hooksClientFor(f.r.client, p)
		require.NoError(t, err)
		assert.Same(t, f.org, c, "%q is served by the organisation host", p)
	}

	_, err := hooksClientFor(&client.AggregatedClient{ServiceHooksClient: f.org}, "rm")
	assert.Error(t, err, "a release publisher without a release-host client is an error, not a silent org-host call")
}

func TestUnitServicehookSubscription_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newSubscriptionFixture(t)
	plan := plannedSubscription(t, "tfs", "git.push",
		map[string]string{"projectId": "p"},
		map[string]string{"url": "https://hook", "resourceDetailsToSend": "minimal"},
		map[string]string{"basicAuthPassword": "s3cret"})

	// The service adds inputs of its own and never returns the secret. GetSubscription
	// is not expected: the eventually consistent read after a write must not be trusted
	// (an unexpected call fails the test).
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, map[string]string{"url": "https://hook", "resourceDetailsToSend": "minimal", "basicAuthPassword": "s3cret"}, *args.Subscription.ConsumerInputs)
			return apiSubscription("tfs", "git.push",
				map[string]string{"url": "https://hook", "resourceDetailsToSend": "minimal", "messagesToSend": "all", "acceptUntrustedCerts": "False"},
				map[string]string{"projectId": "p", "repository": ""}), nil
		},
	)

	resp := &resource.CreateResponse{State: emptySubscriptionState(t, f.r)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: subscriptionPlan(t, f.r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got subscriptionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testSubscriptionID, got.ID.ValueString())
	assert.Equal(t, "enabled", got.Status.ValueString())
	assert.Equal(t, "Any branch", got.EventDescription.ValueString())
	assert.Equal(t, "To host example.com", got.ActionDescription.ValueString())
	assert.True(t, got.ResourceVersion.IsNull(), "an unknown resource version the service did not return becomes null, not unknown")
	assert.Equal(t, map[string]string{"url": "https://hook", "resourceDetailsToSend": "minimal"}, goMap(t, got.ConsumerInputs), "defaults the service added are not in state")
	assert.Equal(t, map[string]string{"projectId": "p"}, goMap(t, got.PublisherInputs))
	assert.Equal(t, map[string]string{"basicAuthPassword": "s3cret"}, goMap(t, got.SensitiveConsumerInputs), "secret inputs come from the plan")
}

func TestUnitServicehookSubscription_Create_ReleasePublisherUsesReleaseHost(t *testing.T) {
	f := newSubscriptionFixture(t)
	plan := plannedSubscription(t, "rm", "ms.vss-release.release-created-event", nil, map[string]string{"url": "https://hook"}, nil)
	f.release.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(
		apiSubscription("rm", "ms.vss-release.release-created-event", map[string]string{"url": "https://hook"}, map[string]string{}), nil,
	)

	resp := &resource.CreateResponse{State: emptySubscriptionState(t, f.r)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: subscriptionPlan(t, f.r, plan)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got subscriptionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.PublisherInputs.IsNull(), "no publisher inputs configured, none in state")
}

func TestUnitServicehookSubscription_Create_Error(t *testing.T) {
	f := newSubscriptionFixture(t)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	plan := plannedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)

	resp := &resource.CreateResponse{State: emptySubscriptionState(t, f.r)}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: subscriptionPlan(t, f.r, plan)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a failed create leaves no state")
}

func TestUnitServicehookSubscription_Read(t *testing.T) {
	ctx := context.Background()
	id := uuid.MustParse(testSubscriptionID)

	t.Run("a deleted subscription is removed from state", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), servicehooks.GetSubscriptionArgs{SubscriptionId: &id}).Return(nil, notFound())
		state := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, state)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, state)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull(), "404 means gone: the resource is removed")
	})

	t.Run("any other error is returned, never treated as gone", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		state := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, state)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, state)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull(), "state is kept on an error")
	})

	t.Run("a value changed outside terraform shows as drift, secrets are kept", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			apiSubscription("tfs", "git.push", map[string]string{"url": "https://changed", "messagesToSend": "all"}, map[string]string{"projectId": "p"}), nil,
		)
		state := storedSubscription(t, "tfs", "git.push", map[string]string{"projectId": "p"}, map[string]string{"url": "https://hook"}, map[string]string{"basicAuthPassword": "s"})

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, state)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, state)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got subscriptionModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, map[string]string{"url": "https://changed"}, goMap(t, got.ConsumerInputs))
		assert.Equal(t, map[string]string{"basicAuthPassword": "s"}, goMap(t, got.SensitiveConsumerInputs))
	})

	t.Run("a release publisher is read from the release host only", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			apiSubscription("rm", "ms.vss-release.release-created-event", map[string]string{"url": "u"}, map[string]string{}), nil,
		)
		state := storedSubscription(t, "rm", "ms.vss-release.release-created-event", nil, map[string]string{"url": "u"}, nil)

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, state)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, state)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("an import reads every input and finds a release subscription on the release host", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
			apiSubscription("rm", "ms.vss-release.release-created-event",
				map[string]string{"url": "u", "messagesToSend": "all"}, map[string]string{"releaseDefinitionId": "7"}), nil,
		)
		imported := subscriptionModel{
			ID: types.StringValue(testSubscriptionID), PublisherID: types.StringNull(), EventType: types.StringNull(),
			ConsumerID: types.StringNull(), ConsumerActionID: types.StringNull(),
			PublisherInputs: types.MapNull(types.StringType), ConsumerInputs: types.MapNull(types.StringType),
			SensitiveConsumerInputs: types.MapNull(types.StringType), Status: types.StringNull(),
			ResourceVersion: types.StringNull(), EventDescription: types.StringNull(), ActionDescription: types.StringNull(),
		}

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, imported)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, imported)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		var got subscriptionModel
		require.False(t, resp.State.Get(ctx, &got).HasError())
		assert.Equal(t, "rm", got.PublisherID.ValueString())
		assert.Equal(t, map[string]string{"url": "u", "messagesToSend": "all"}, goMap(t, got.ConsumerInputs))
		assert.Equal(t, map[string]string{"releaseDefinitionId": "7"}, goMap(t, got.PublisherInputs))
	})

	t.Run("an import of an id that exists on neither host is gone", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		imported := subscriptionModel{
			ID: types.StringValue(testSubscriptionID), PublisherInputs: types.MapNull(types.StringType),
			ConsumerInputs: types.MapNull(types.StringType), SensitiveConsumerInputs: types.MapNull(types.StringType),
		}

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, imported)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, imported)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("an error from the release host on the fallback is returned", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, notFound())
		f.release.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("500"))
		imported := subscriptionModel{
			ID: types.StringValue(testSubscriptionID), PublisherInputs: types.MapNull(types.StringType),
			ConsumerInputs: types.MapNull(types.StringType), SensitiveConsumerInputs: types.MapNull(types.StringType),
		}

		resp := &resource.ReadResponse{State: subscriptionState(t, f.r, imported)}
		f.r.Read(ctx, resource.ReadRequest{State: subscriptionState(t, f.r, imported)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookSubscription_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	f := newSubscriptionFixture(t)
	ctx := context.Background()
	prior := storedSubscription(t, "tfs", "git.push", map[string]string{"projectId": "p", "branch": "refs/heads/main"},
		map[string]string{"url": "https://old"}, map[string]string{"basicAuthPassword": "old"})
	plan := plannedSubscription(t, "tfs", "git.push", map[string]string{"projectId": "p", "branch": "refs/heads/release"},
		map[string]string{"url": "https://new"}, map[string]string{"basicAuthPassword": "new"})
	plan.ID = prior.ID
	plan.Status = types.StringValue("disabledByUser")
	plan.ResourceVersion = types.StringNull()

	id := uuid.MustParse(testSubscriptionID)
	disabled := servicehooks.SubscriptionStatusValues.DisabledByUser
	updated := apiSubscription("tfs", "git.push", map[string]string{"url": "https://new", "messagesToSend": "all"}, map[string]string{"projectId": "p", "branch": "refs/heads/release"})
	updated.Status = &disabled

	// ReplaceSubscription only: a GET straight after the PUT may still return the
	// old subscription, so none is issued (an unexpected call fails the test).
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, id, *args.SubscriptionId)
			assert.Equal(t, id, *args.Subscription.Id)
			assert.Equal(t, disabled, *args.Subscription.Status)
			assert.Equal(t, map[string]string{"url": "https://new", "basicAuthPassword": "new"}, *args.Subscription.ConsumerInputs)
			return updated, nil
		},
	)

	resp := &resource.UpdateResponse{State: subscriptionState(t, f.r, prior)}
	f.r.Update(ctx, resource.UpdateRequest{Plan: subscriptionPlan(t, f.r, plan), State: subscriptionState(t, f.r, prior)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got subscriptionModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, testSubscriptionID, got.ID.ValueString())
	assert.Equal(t, "disabledByUser", got.Status.ValueString())
	assert.Equal(t, map[string]string{"url": "https://new"}, goMap(t, got.ConsumerInputs))
	assert.Equal(t, "refs/heads/release", goMap(t, got.PublisherInputs)["branch"])
	assert.Equal(t, map[string]string{"basicAuthPassword": "new"}, goMap(t, got.SensitiveConsumerInputs))
}

func TestUnitServicehookSubscription_Update_Error(t *testing.T) {
	f := newSubscriptionFixture(t)
	prior := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "https://old"}, nil)
	plan := plannedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "https://new"}, nil)
	plan.ID = prior.ID
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &resource.UpdateResponse{State: subscriptionState(t, f.r, prior)}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: subscriptionPlan(t, f.r, plan), State: subscriptionState(t, f.r, prior)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestUnitServicehookSubscription_Delete(t *testing.T) {
	ctx := context.Background()
	id := uuid.MustParse(testSubscriptionID)

	t.Run("routes by publisher", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.release.EXPECT().DeleteSubscription(gomock.Any(), servicehooks.DeleteSubscriptionArgs{SubscriptionId: &id}).Return(nil)
		state := storedSubscription(t, "rm", "ms.vss-release.release-created-event", nil, map[string]string{"url": "u"}, nil)
		resp := &resource.DeleteResponse{State: subscriptionState(t, f.r, state)}
		f.r.Delete(ctx, resource.DeleteRequest{State: subscriptionState(t, f.r, state)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("already deleted is not an error", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(notFound())
		state := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)
		resp := &resource.DeleteResponse{State: subscriptionState(t, f.r, state)}
		f.r.Delete(ctx, resource.DeleteRequest{State: subscriptionState(t, f.r, state)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})

	t.Run("any other error is returned", func(t *testing.T) {
		f := newSubscriptionFixture(t)
		f.org.EXPECT().DeleteSubscription(gomock.Any(), gomock.Any()).Return(errors.New("403"))
		state := storedSubscription(t, "tfs", "git.push", nil, map[string]string{"url": "u"}, nil)
		resp := &resource.DeleteResponse{State: subscriptionState(t, f.r, state)}
		f.r.Delete(ctx, resource.DeleteRequest{State: subscriptionState(t, f.r, state)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookSubscription_ImportState(t *testing.T) {
	r := NewServicehookSubscriptionResource().(*servicehookSubscriptionResource)

	resp := &resource.ImportStateResponse{State: emptySubscriptionState(t, r)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: testSubscriptionID}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got subscriptionModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, testSubscriptionID, got.ID.ValueString())

	for _, bad := range []string{"", "not-a-uuid", testSubscriptionID + "/x"} {
		resp := &resource.ImportStateResponse{State: emptySubscriptionState(t, r)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, resp)
		assert.True(t, resp.Diagnostics.HasError(), "import id %q must be rejected", bad)
	}
}

func TestUnitServicehookSubscription_Configure(t *testing.T) {
	r := NewServicehookSubscriptionResource().(*servicehookSubscriptionResource)

	resp := &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, resp)
	assert.False(t, resp.Diagnostics.HasError(), "nil provider data is a no-op")

	resp = &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "wrong"}, resp)
	assert.True(t, resp.Diagnostics.HasError())

	agg := &client.AggregatedClient{}
	resp = &resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	assert.Same(t, agg, r.client)
}

func TestUnitServicehookSubscription_Metadata(t *testing.T) {
	var resp resource.MetadataResponse
	NewServicehookSubscriptionResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_subscription", resp.TypeName)
}

// TestUnitServicehookSubscription_Create_ExternalPublishers covers the event
// types that need a real connection and so have no live test here (github,
// bitbucket, jenkins, azurecontainerregistry, dockerhub): the request carries the
// publisher, event type and inputs as configured and goes to the host that serves
// the publisher.
func TestUnitServicehookSubscription_Create_ExternalPublishers(t *testing.T) {
	cases := []struct {
		publisher, eventType string
		inputs               map[string]string
		releaseHost          bool
	}{
		{"github", "externalgit.push", map[string]string{"repo": "o/r", "connectedServiceId": "c"}, false},
		{"github", "externalgit.pullrequest", map[string]string{"repo": "o/r", "connectedServiceId": "c"}, false},
		{"github", "externalgit.issuecomment", map[string]string{"repo": "o/r", "connectedServiceId": "c"}, false},
		{"bitbucket", "externalgit.push", map[string]string{"repo": "w/r", "connectedServiceId": "c"}, false},
		{"bitbucket", "externalgit.pullrequest", map[string]string{"repo": "w/r", "connectedServiceId": "c"}, false},
		{"jenkins", "externalbuild.completed", map[string]string{"job.name": "j", "job.result": "[Any]", "connectedServiceId": "c"}, false},
		{"azurecontainerregistry", "acr.push", map[string]string{"registry": "r", "location": "l", "repository": "p", "connectedServiceId": "c"}, true},
		{"dockerhub", "dockerhub.push", map[string]string{"repo": "library/alpine", "connectedServiceId": "c"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.publisher+"/"+tc.eventType, func(t *testing.T) {
			f := newSubscriptionFixture(t)
			target := f.org
			if tc.releaseHost {
				target = f.release
			}
			target.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
					assert.Equal(t, tc.publisher, *args.Subscription.PublisherId)
					assert.Equal(t, tc.eventType, *args.Subscription.EventType)
					assert.Equal(t, tc.inputs, *args.Subscription.PublisherInputs)
					return apiSubscription(tc.publisher, tc.eventType, map[string]string{"url": "u"}, tc.inputs), nil
				},
			)

			plan := plannedSubscription(t, tc.publisher, tc.eventType, tc.inputs, map[string]string{"url": "u"}, nil)
			resp := &resource.CreateResponse{State: emptySubscriptionState(t, f.r)}
			f.r.Create(context.Background(), resource.CreateRequest{Plan: subscriptionPlan(t, f.r, plan)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got subscriptionModel
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, tc.inputs, goMap(t, got.PublisherInputs))
		})
	}
}
