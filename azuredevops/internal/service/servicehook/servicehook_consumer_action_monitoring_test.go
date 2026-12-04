//go:build all || servicehook

package servicehook

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	datadogType       = "betterado_servicehook_datadog_post_event_in_datadog"
	grafanaType       = "betterado_servicehook_grafana_add_annotation"
	jenkinsGenericTyp = "betterado_servicehook_jenkins_trigger_generic_build"
	jenkinsGitType    = "betterado_servicehook_jenkins_trigger_git_build"

	datadogKey = "0123456789abcdef0123456789abcdef"
)

// monitoringResources are the four typed consumer action resources of servicehook-07.
var monitoringResources = map[string]func() resource.Resource{
	datadogType:       NewServicehookDatadogPostEventInDatadogResource,
	grafanaType:       NewServicehookGrafanaAddAnnotationResource,
	jenkinsGenericTyp: NewServicehookJenkinsTriggerGenericBuildResource,
	jenkinsGitType:    NewServicehookJenkinsTriggerGitBuildResource,
}

// monitoringPlan is a plan: the common computed attributes unknown, the given inputs set.
func monitoringPlan(t *testing.T, r *consumerActionResource, publisher, eventType string, inputs map[string]attr.Value) tfsdk.Plan {
	t.Helper()
	values := map[string]attr.Value{
		"id": types.StringUnknown(), "publisher_id": types.StringValue(publisher), "event_type": types.StringValue(eventType),
		"status": types.StringUnknown(), "resource_version": types.StringUnknown(),
		"event_description": types.StringUnknown(), "action_description": types.StringUnknown(),
	}
	for k, v := range inputs {
		values[k] = v
	}
	return consumerActionTestPlan(t, r, values)
}

// monitoringValidates runs the validators of one string attribute against a
// value and reports whether they accept it.
func monitoringValidates(t *testing.T, typeName, attribute, value string) bool {
	t.Helper()
	r := monitoringResources[typeName]().(*consumerActionResource)
	attrSchema, ok := consumerActionTestSchemaOf(t, r).Schema.Attributes[attribute].(schema.StringAttribute)
	require.True(t, ok, "%s.%s is not a string attribute", typeName, attribute)
	require.NotEmpty(t, attrSchema.Validators, "%s.%s has no validators", typeName, attribute)
	for _, v := range attrSchema.Validators {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func s(v string) attr.Value { return types.StringValue(v) }

func TestUnitMonitoringConsumerAction_SchemasAreValidAndNamed(t *testing.T) {
	for typeName, newResource := range monitoringResources {
		t.Run(typeName, func(t *testing.T) {
			r := newResource()
			var meta resource.MetadataResponse
			r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
			assert.Equal(t, typeName, meta.TypeName)

			var resp resource.SchemaResponse
			r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
			for _, name := range []string{"id", "publisher_id", "event_type", "publisher_inputs", "status", "resource_version", "event_description", "action_description", "business_justification"} {
				assert.Contains(t, resp.Schema.Attributes, name)
			}
			assert.True(t, resp.Schema.Attributes["publisher_id"].IsRequired())
			assert.True(t, resp.Schema.Attributes["event_type"].IsRequired())
			_, importable := r.(resource.ResourceWithImportState)
			assert.True(t, importable)
		})
	}
}

func TestUnitMonitoringConsumerAction_RequiredAndSensitiveAttributes(t *testing.T) {
	want := map[string]struct{ required, optional, secret []string }{
		datadogType: {
			required: []string{"api_key", "account_type"},
			optional: []string{"business_justification"},
			secret:   []string{"api_key"},
		},
		grafanaType: {
			required: []string{"url", "api_token", "tags"},
			optional: []string{"annotation_deployment_duration_window", "text", "dashboard_id", "business_justification"},
			secret:   []string{"api_token"},
		},
		jenkinsGenericTyp: {
			required: []string{"server_base_url", "username", "password", "build_name"},
			optional: []string{"use_tfs_plugin", "build_auth_token", "build_parameterized", "build_params", "business_justification"},
			secret:   []string{"password", "build_auth_token"},
		},
		jenkinsGitType: {
			required: []string{"server_base_url", "username", "password"},
			optional: []string{"use_tfs_plugin", "business_justification"},
			secret:   []string{"password"},
		},
	}
	for typeName, w := range want {
		t.Run(typeName, func(t *testing.T) {
			sch := consumerActionTestSchemaOf(t, monitoringResources[typeName]().(*consumerActionResource)).Schema
			for _, n := range w.required {
				require.Contains(t, sch.Attributes, n)
				assert.True(t, sch.Attributes[n].IsRequired(), n)
			}
			for _, n := range w.optional {
				require.Contains(t, sch.Attributes, n)
				assert.True(t, sch.Attributes[n].IsOptional(), n)
			}
			var got []string
			for n, a := range sch.Attributes {
				if a.IsSensitive() {
					got = append(got, n)
				}
			}
			assert.ElementsMatch(t, w.secret, got)
		})
	}
}

func TestUnitMonitoringConsumerAction_Datadog_CreateBuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookDatadogPostEventInDatadogResource)
	// No GetSubscription is expected: state comes from the POST response.
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "datadog", *sub.ConsumerId)
			assert.Equal(t, "postEventInDatadog", *sub.ConsumerActionId)
			assert.Equal(t, map[string]string{"apiKey": datadogKey, "accountType": "eu"}, *sub.ConsumerInputs)
			// The service never returns the API key.
			return consumerActionTestAPISubscription("datadog", "postEventInDatadog", "tfs", "workitem.created",
				map[string]string{"accountType": "eu", "businessJustification": ""}), nil
		},
	)

	plan := monitoringPlan(t, f.r, "tfs", "workitem.created", map[string]attr.Value{
		"api_key": s(datadogKey), "account_type": s("eu"), "business_justification": types.StringUnknown(),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, consumerActionTestSubscriptionID, consumerActionTestStr(t, resp.State, "id").ValueString())
	assert.Equal(t, datadogKey, consumerActionTestStr(t, resp.State, "api_key").ValueString(), "the secret is kept from the configuration")
	assert.Equal(t, "eu", consumerActionTestStr(t, resp.State, "account_type").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "business_justification").IsNull())
}

func TestUnitMonitoringConsumerAction_Grafana_UsesTheReleaseHostAndSendsTheBooleanAsAString(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookGrafanaAddAnnotationResource)
	f.release.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			sub := args.Subscription
			assert.Equal(t, "grafana", *sub.ConsumerId)
			assert.Equal(t, "addAnnotation", *sub.ConsumerActionId)
			assert.Equal(t, "rm", *sub.PublisherId)
			assert.Equal(t, map[string]string{
				"url": "https://grafana.example.com", "apiToken": "token", "tags": "release,prod",
				"annotationDeploymentDurationWindow": "true", "dashboardId": "dash-1",
			}, *sub.ConsumerInputs)
			// A service that stores a boolean writes it capitalised.
			return consumerActionTestAPISubscription("grafana", "addAnnotation", "rm", "ms.vss-release.deployment-completed-event",
				map[string]string{
					"url": "https://grafana.example.com", "tags": "release,prod",
					"annotationDeploymentDurationWindow": "True", "dashboardId": "dash-1",
				}), nil
		},
	)

	plan := monitoringPlan(t, f.r, "rm", "ms.vss-release.deployment-completed-event", map[string]attr.Value{
		"url": s("https://grafana.example.com"), "api_token": s("token"), "tags": s("release,prod"),
		"annotation_deployment_duration_window": types.BoolValue(true), "dashboard_id": s("dash-1"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, consumerActionTestBool(t, resp.State, "annotation_deployment_duration_window").ValueBool())
	assert.Equal(t, "dash-1", consumerActionTestStr(t, resp.State, "dashboard_id").ValueString())
	assert.Equal(t, "token", consumerActionTestStr(t, resp.State, "api_token").ValueString())
	assert.True(t, consumerActionTestStr(t, resp.State, "text").IsNull())
}

func TestUnitMonitoringConsumerAction_JenkinsGeneric_CreateSendsEveryInput(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookJenkinsTriggerGenericBuildResource)
	const params = "branch:main\nenv:prod"
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "jenkins", *args.Subscription.ConsumerId)
			assert.Equal(t, "triggerGenericBuild", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{
				"serverBaseUrl": "https://jenkins.example.com", "username": "ci", "password": "pw",
				"buildName": "app", "useTfsPlugin": "built-in", "buildAuthToken": "tok",
				"buildParameterized": "true", "buildParams": params, "businessJustification": "why",
			}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("jenkins", "triggerGenericBuild", "tfs", "git.push", map[string]string{
				"serverBaseUrl": "https://jenkins.example.com", "username": "ci",
				"buildName": "app", "useTfsPlugin": "built-in", "buildParameterized": "True", "buildParams": params,
				"businessJustification": "why",
			}), nil
		},
	)

	plan := monitoringPlan(t, f.r, "tfs", "git.push", map[string]attr.Value{
		"server_base_url": s("https://jenkins.example.com"), "username": s("ci"), "password": s("pw"),
		"build_name": s("app"), "use_tfs_plugin": s("built-in"), "build_auth_token": s("tok"),
		"build_parameterized": types.BoolValue(true), "build_params": s(params), "business_justification": s("why"),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "pw", consumerActionTestStr(t, resp.State, "password").ValueString())
	assert.Equal(t, "tok", consumerActionTestStr(t, resp.State, "build_auth_token").ValueString())
	assert.Equal(t, params, consumerActionTestStr(t, resp.State, "build_params").ValueString())
	assert.True(t, consumerActionTestBool(t, resp.State, "build_parameterized").ValueBool())
}

// A rename must come back from the write's own response: a read straight after
// the PUT can still show the old build name. gomock fails on any GET.
func TestUnitMonitoringConsumerAction_JenkinsGeneric_UpdateBuildsStateFromTheWriteResponse(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookJenkinsTriggerGenericBuildResource)
	prior := consumerActionTestState(t, f.r, map[string]attr.Value{
		"id": s(consumerActionTestSubscriptionID), "publisher_id": s("tfs"), "event_type": s("git.push"),
		"status": s("enabled"), "resource_version": s("1.0"),
		"event_description": s("d"), "action_description": s("a"),
		"server_base_url": s("https://jenkins.example.com"), "username": s("ci"), "password": s("pw"), "build_name": s("old"),
	})
	plan := monitoringPlan(t, f.r, "tfs", "git.push", map[string]attr.Value{
		"id": s(consumerActionTestSubscriptionID), "status": s("enabled"), "resource_version": s("1.0"),
		"server_base_url": s("https://jenkins.example.com"), "username": s("ci"), "password": s("pw2"), "build_name": s("renamed"),
	})
	f.org.EXPECT().ReplaceSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ReplaceSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, consumerActionTestSubscriptionID, args.SubscriptionId.String())
			assert.Equal(t, "renamed", (*args.Subscription.ConsumerInputs)["buildName"])
			assert.Equal(t, "pw2", (*args.Subscription.ConsumerInputs)["password"])
			return consumerActionTestAPISubscription("jenkins", "triggerGenericBuild", "tfs", "git.push", map[string]string{
				"serverBaseUrl": "https://jenkins.example.com", "username": "ci", "buildName": "renamed",
			}), nil
		},
	)

	resp := resource.UpdateResponse{State: prior}
	f.r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed", consumerActionTestStr(t, resp.State, "build_name").ValueString())
	assert.Equal(t, "pw2", consumerActionTestStr(t, resp.State, "password").ValueString())
}

func TestUnitMonitoringConsumerAction_JenkinsGit_CreateSendsTheConnectionOnly(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookJenkinsTriggerGitBuildResource)
	f.org.EXPECT().CreateSubscription(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.CreateSubscriptionArgs) (*servicehooks.Subscription, error) {
			assert.Equal(t, "triggerGitBuild", *args.Subscription.ConsumerActionId)
			assert.Equal(t, map[string]string{"serverBaseUrl": "https://jenkins.example.com", "username": "ci", "password": "pw"}, *args.Subscription.ConsumerInputs)
			return consumerActionTestAPISubscription("jenkins", "triggerGitBuild", "tfs", "git.pullrequest.merged", map[string]string{
				"serverBaseUrl": "https://jenkins.example.com", "username": "ci",
			}), nil
		},
	)
	plan := monitoringPlan(t, f.r, "tfs", "git.pullrequest.merged", map[string]attr.Value{
		"server_base_url": s("https://jenkins.example.com"), "username": s("ci"), "password": s("pw"),
		"use_tfs_plugin": types.StringUnknown(), "business_justification": types.StringUnknown(),
	})
	resp := resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.True(t, consumerActionTestStr(t, resp.State, "use_tfs_plugin").IsNull(), "an input the service does not return and the configuration never set stays null")
}

func TestUnitMonitoringConsumerAction_ImportRefusesAnotherConsumersSubscription(t *testing.T) {
	f := newConsumerActionTestFixture(t, NewServicehookJenkinsTriggerGitBuildResource)
	f.org.EXPECT().GetSubscription(gomock.Any(), gomock.Any()).Return(
		consumerActionTestAPISubscription("jenkins", "triggerGenericBuild", "tfs", "git.push", map[string]string{"username": "ci"}), nil,
	)

	state := consumerActionTestState(t, f.r, map[string]attr.Value{"id": s(consumerActionTestSubscriptionID)})
	resp := resource.ReadResponse{State: state}
	f.r.Read(context.Background(), resource.ReadRequest{State: state}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "jenkins/triggerGenericBuild")
}

func TestUnitMonitoringConsumerAction_Validators(t *testing.T) {
	cases := []struct {
		name      string
		typeName  string
		attribute string
		value     string
		want      bool
	}{
		{"datadog key of 32 characters", datadogType, "api_key", datadogKey, true},
		{"datadog key too short", datadogType, "api_key", strings.Repeat("a", 31), false},
		{"datadog key too long", datadogType, "api_key", strings.Repeat("a", 33), false},
		{"datadog key with punctuation", datadogType, "api_key", strings.Repeat("a", 31) + "-", false},
		{"datadog account standard", datadogType, "account_type", "standard", true},
		{"datadog account gov", datadogType, "account_type", "gov", true},
		{"datadog account us is not an id", datadogType, "account_type", "us", false},
		{"datadog takes any event", datadogType, "event_type", "workitem.created", true},
		{"datadog justification over the limit", datadogType, "business_justification", strings.Repeat("a", 1025), false},

		{"grafana https url", grafanaType, "url", "https://grafana.example.com", true},
		{"grafana url without a scheme", grafanaType, "url", "grafana.example.com", false},
		{"grafana empty tags", grafanaType, "tags", "", false},
		{"grafana empty token", grafanaType, "api_token", "", false},
		{"grafana empty dashboard", grafanaType, "dashboard_id", "", false},
		{"grafana takes the deployment event", grafanaType, "event_type", "ms.vss-release.deployment-completed-event", true},
		{"grafana rejects another event", grafanaType, "event_type", "ms.vss-release.release-created-event", false},

		{"jenkins url", jenkinsGenericTyp, "server_base_url", "http://jenkins.example.com:8080/", true},
		{"jenkins url without a scheme", jenkinsGenericTyp, "server_base_url", "jenkins.example.com", false},
		{"jenkins empty user", jenkinsGenericTyp, "username", "", false},
		{"jenkins empty build name", jenkinsGenericTyp, "build_name", "", false},
		{"jenkins one build parameter", jenkinsGenericTyp, "build_params", "branch:main", true},
		{"jenkins two build parameters", jenkinsGenericTyp, "build_params", "branch:main\nenv: prod", true},
		{"jenkins build parameter without a colon", jenkinsGenericTyp, "build_params", "branch", false},
		{"jenkins generic takes git.push", jenkinsGenericTyp, "event_type", "git.push", true},
		{"jenkins generic takes build.complete", jenkinsGenericTyp, "event_type", "build.complete", true},
		{"jenkins generic takes tfvc.checkin", jenkinsGenericTyp, "event_type", "tfvc.checkin", true},
		{"jenkins generic takes the deployment event", jenkinsGenericTyp, "event_type", "ms.vss-release.deployment-completed-event", true},
		{"jenkins generic rejects workitem.created", jenkinsGenericTyp, "event_type", "workitem.created", false},
		{"jenkins git takes git.push", jenkinsGitType, "event_type", "git.push", true},
		{"jenkins git takes a merged pull request", jenkinsGitType, "event_type", "git.pullrequest.merged", true},
		{"jenkins git rejects build.complete", jenkinsGitType, "event_type", "build.complete", false},
		{"jenkins git empty integration level", jenkinsGitType, "use_tfs_plugin", "", false},
		{"jenkins git url", jenkinsGitType, "server_base_url", "https://ci.example.com", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, monitoringValidates(t, tc.typeName, tc.attribute, tc.value))
		})
	}
}
