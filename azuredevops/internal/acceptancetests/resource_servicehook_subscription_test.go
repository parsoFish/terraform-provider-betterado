//go:build (all || resource_servicehook_subscription) && !exclude_resource_servicehook_subscription

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const subscriptionType = "betterado_servicehook_subscription"

// subscriptionSpec is one betterado_servicehook_subscription block of a test config.
type subscriptionSpec struct {
	name            string // terraform resource name
	publisher       string
	eventType       string
	consumer        string
	action          string
	publisherInputs map[string]string
	consumerInputs  map[string]string
	secretInputs    map[string]string
	status          string
}

// hcl renders the block. Map keys are sorted so the config is stable.
func (s subscriptionSpec) hcl() string {
	var b strings.Builder
	fmt.Fprintf(&b, "resource %q %q {\n", subscriptionType, s.name)
	fmt.Fprintf(&b, "  publisher_id       = %q\n", s.publisher)
	fmt.Fprintf(&b, "  event_type         = %q\n", s.eventType)
	fmt.Fprintf(&b, "  consumer_id        = %q\n", s.consumer)
	fmt.Fprintf(&b, "  consumer_action_id = %q\n", s.action)
	if s.status != "" {
		fmt.Fprintf(&b, "  status             = %q\n", s.status)
	}
	writeHCLMap(&b, "publisher_inputs", s.publisherInputs)
	writeHCLMap(&b, "consumer_inputs", s.consumerInputs)
	writeHCLMap(&b, "sensitive_consumer_inputs", s.secretInputs)
	b.WriteString("}\n")
	return b.String()
}

func writeHCLMap(b *strings.Builder, attr string, m map[string]string) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(b, "  %s = {\n", attr)
	for _, k := range keys {
		fmt.Fprintf(b, "    %q = %q\n", k, m[k])
	}
	b.WriteString("  }\n")
}

func subscriptionConfig(specs ...subscriptionSpec) string {
	var b strings.Builder
	for _, s := range specs {
		b.WriteString(s.hcl())
		b.WriteString("\n")
	}
	return b.String()
}

// webhookSpec is a subscription whose consumer is the webHooks/httpRequest action.
func webhookSpec(name, publisher, eventType, url string, publisherInputs map[string]string) subscriptionSpec {
	return subscriptionSpec{
		name: name, publisher: publisher, eventType: eventType,
		consumer: "webHooks", action: "httpRequest",
		publisherInputs: publisherInputs,
		consumerInputs:  map[string]string{"url": url},
	}
}

// getSubscriptionFromAPI reads a subscription through the host that serves its publisher.
func getSubscriptionFromAPI(id, publisher string) (*servicehooks.Subscription, error) {
	clients, err := getDirectClient()
	if err != nil {
		return nil, fmt.Errorf("build client: %w", err)
	}
	subID, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("invalid subscription ID %q: %w", id, err)
	}
	hooks := clients.ServiceHooksClient
	switch publisher {
	case "rm", "azurecontainerregistry", "dockerhub":
		hooks = clients.ServiceHooksReleaseClient
	}
	return hooks.GetSubscription(context.Background(), servicehooks.GetSubscriptionArgs{SubscriptionId: &subID})
}

// checkServicehookSubscriptionDestroyed asserts, against the service, that
// every subscription of the config is gone. The service can keep returning a
// deleted subscription for a few seconds, so each lookup is retried.
func checkServicehookSubscriptionDestroyed(s *terraform.State) error {
	for _, res := range s.RootModule().Resources {
		if res.Type != subscriptionType {
			continue
		}
		id, publisher := res.Primary.ID, res.Primary.Attributes["publisher_id"]
		if err := testutils.EventuallyGone(func() error {
			if _, err := getSubscriptionFromAPI(id, publisher); err == nil {
				return fmt.Errorf("servicehook subscription %s still exists after destroy", id)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// checkSubscriptionOnService reads the subscription back from the service and
// compares it with what the test configured, so the check does not rest on state alone.
func checkSubscriptionOnService(tfNode, eventType string, wantStatus servicehooks.SubscriptionStatus, wantConsumerInputs map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		sub, err := getSubscriptionFromAPI(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err != nil {
			return fmt.Errorf("reading subscription %s from the service: %w", res.Primary.ID, err)
		}
		if sub.EventType == nil || *sub.EventType != eventType {
			return fmt.Errorf("service has event type %v, want %s", sub.EventType, eventType)
		}
		if sub.Status == nil || *sub.Status != wantStatus {
			return fmt.Errorf("service has status %v, want %s", sub.Status, wantStatus)
		}
		for k, want := range wantConsumerInputs {
			if sub.ConsumerInputs == nil || (*sub.ConsumerInputs)[k] != want {
				return fmt.Errorf("service has consumer input %s=%v, want %s", k, sub.ConsumerInputs, want)
			}
		}
		return nil
	}
}

// captureServicehookSubscriptionEvidence stores the service's own view of the
// subscription as live evidence. Best effort: a capture failure never fails the test.
func captureServicehookSubscriptionEvidence(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return nil
		}
		sub, err := getSubscriptionFromAPI(res.Primary.ID, res.Primary.Attributes["publisher_id"])
		if err != nil || sub == nil {
			return nil
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		apiURL := fmt.Sprintf("%s/_apis/hooks/subscriptions/%s?api-version=7.1", orgURL, res.Primary.ID)
		_ = testutils.CaptureLiveEvidence("acceptance-resource-servicehook-subscription", apiURL, sub)
		return nil
	}
}

// checkEventTypes asserts, for each resource name, its event_type and that the
// service holds an enabled subscription of that type.
func checkEventTypes(resourceToEvent map[string]string) resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, 2*len(resourceToEvent))
	names := make([]string, 0, len(resourceToEvent))
	for name := range resourceToEvent {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		node := subscriptionType + "." + name
		checks = append(
			checks,
			resource.TestCheckResourceAttr(node, "event_type", resourceToEvent[name]),
			resource.TestCheckResourceAttrSet(node, "event_description"),
			checkSubscriptionOnService(node, resourceToEvent[name], servicehooks.SubscriptionStatusValues.Enabled, nil),
		)
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// subscriptionImportStep imports the first subscription of a config and checks
// that the service's inputs come back. The input maps are not compared with
// state: an import keeps every input the service returns, including the ones it
// defaults itself, and the secret inputs are never returned.
func subscriptionImportStep(tfNode string, wantPublisherInput string) resource.TestStep {
	return resource.TestStep{
		ResourceName:      tfNode,
		ImportState:       true,
		ImportStateVerify: true,
		ImportStateVerifyIgnore: []string{
			"publisher_inputs", "consumer_inputs", "sensitive_consumer_inputs",
		},
		ImportStateCheck: func(states []*terraform.InstanceState) error {
			if len(states) != 1 {
				return fmt.Errorf("imported %d resources, want 1", len(states))
			}
			attrs := states[0].Attributes
			if attrs["publisher_id"] == "" || attrs["consumer_inputs.url"] == "" {
				return fmt.Errorf("import did not read the publisher and consumer inputs: %v", attrs)
			}
			if wantPublisherInput != "" && attrs["publisher_inputs."+wantPublisherInput] == "" {
				return fmt.Errorf("import did not read publisher input %q: %v", wantPublisherInput, attrs)
			}
			return nil
		},
	}
}

// TestAccServicehookSubscription_basic covers create, idempotency, in-place
// update of inputs, secret inputs and status, import, and destroy, on a tfs
// event delivered to a webhook.
func TestAccServicehookSubscription_basic(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	hook := testutils.GenerateResourceName()
	tfNode := subscriptionType + ".test"
	urlA := "https://example.com/" + hook + "/a"
	urlB := "https://example.com/" + hook + "/b"

	specA := webhookSpec("test", "tfs", "git.push", urlA, map[string]string{"projectId": projectID, "branch": "refs/heads/main"})
	specA.consumerInputs["resourceDetailsToSend"] = "minimal"
	specA.consumerInputs["messagesToSend"] = "none"
	specA.secretInputs = map[string]string{"basicAuthPassword": "first-" + hook}

	specB := webhookSpec("test", "tfs", "git.push", urlB, map[string]string{"projectId": projectID, "branch": "refs/heads/release"})
	specB.consumerInputs["resourceDetailsToSend"] = "all"
	specB.consumerInputs["messagesToSend"] = "text"
	specB.secretInputs = map[string]string{"basicAuthPassword": "second-" + hook}
	specB.status = "disabledByUser"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(specA),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tfNode, "id"),
					resource.TestCheckResourceAttr(tfNode, "publisher_id", "tfs"),
					resource.TestCheckResourceAttr(tfNode, "event_type", "git.push"),
					resource.TestCheckResourceAttr(tfNode, "consumer_id", "webHooks"),
					resource.TestCheckResourceAttr(tfNode, "consumer_action_id", "httpRequest"),
					resource.TestCheckResourceAttr(tfNode, "publisher_inputs.projectId", projectID),
					resource.TestCheckResourceAttr(tfNode, "publisher_inputs.branch", "refs/heads/main"),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.url", urlA),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.resourceDetailsToSend", "minimal"),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.messagesToSend", "none"),
					resource.TestCheckResourceAttr(tfNode, "sensitive_consumer_inputs.basicAuthPassword", "first-"+hook),
					resource.TestCheckResourceAttr(tfNode, "status", "enabled"),
					resource.TestCheckResourceAttrSet(tfNode, "event_description"),
					resource.TestCheckResourceAttrSet(tfNode, "action_description"),
					checkSubscriptionOnService(tfNode, "git.push", servicehooks.SubscriptionStatusValues.Enabled,
						map[string]string{"url": urlA, "resourceDetailsToSend": "minimal", "messagesToSend": "none"}),
					captureServicehookSubscriptionEvidence(tfNode),
				),
			},
			{
				Config:             subscriptionConfig(specA),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: subscriptionConfig(specB),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "publisher_inputs.branch", "refs/heads/release"),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.url", urlB),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.resourceDetailsToSend", "all"),
					resource.TestCheckResourceAttr(tfNode, "consumer_inputs.messagesToSend", "text"),
					resource.TestCheckResourceAttr(tfNode, "sensitive_consumer_inputs.basicAuthPassword", "second-"+hook),
					resource.TestCheckResourceAttr(tfNode, "status", "disabledByUser"),
					checkSubscriptionOnService(tfNode, "git.push", servicehooks.SubscriptionStatusValues.DisabledByUser,
						map[string]string{"url": urlB, "resourceDetailsToSend": "all", "messagesToSend": "text"}),
				),
			},
			{
				Config:             subscriptionConfig(specB),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			subscriptionImportStep(tfNode, "projectId"),
		},
	})
}

// TestAccServicehookSubscription_projectEvents covers the project-scoped
// publishers: the distributedtask events and the pipelines events delivered to
// a webhook (servicehook-098, -099, -100, -116, -145).
func TestAccServicehookSubscription_projectEvents(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	hook := testutils.GenerateResourceName()
	inputs := map[string]string{"projectId": projectID}
	url := func(n string) string { return "https://example.com/" + hook + "/" + n }

	events := map[string][2]string{ // resource name -> publisher, event type
		"agentqueue_created":  {"distributedtask", "agentqueue.created"},
		"agentqueue_updated":  {"distributedtask", "agentqueue.updated"},
		"elasticpool_resized": {"distributedtask", "elasticagentpool.resized"},
		"approval_completed":  {"pipelines", "ms.vss-pipelinechecks-events.approval-completed"},
		"approval_pending":    {"pipelines", "ms.vss-pipelinechecks-events.approval-pending"},
		"check_updated":       {"pipelines", "ms.vss-pipelinechecks-events.check-updated-event"},
		"job_state_changed":   {"pipelines", "ms.vss-pipelines.job-state-changed-event"},
		"run_state_changed":   {"pipelines", "ms.vss-pipelines.run-state-changed-event"},
		"stage_state_changed": {"pipelines", "ms.vss-pipelines.stage-state-changed-event"},
	}
	names := make([]string, 0, len(events))
	for n := range events {
		names = append(names, n)
	}
	sort.Strings(names)

	specs := make([]subscriptionSpec, 0, len(names))
	wantEvents := map[string]string{}
	for _, n := range names {
		specs = append(specs, webhookSpec(n, events[n][0], events[n][1], url(n), inputs))
		wantEvents[n] = events[n][1]
	}
	// One resource sets a non-default publisher input to prove a filter round-trips.
	filtered := webhookSpec("run_completed", "pipelines", "ms.vss-pipelines.run-state-changed-event", url("run_completed"),
		map[string]string{"projectId": projectID, "runStateId": "Completed", "runResultId": "Succeeded"})
	specs = append(specs, filtered)
	wantEvents["run_completed"] = filtered.eventType
	config := subscriptionConfig(specs...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkEventTypes(wantEvents),
					resource.TestCheckResourceAttr(subscriptionType+".run_completed", "publisher_inputs.runStateId", "Completed"),
					resource.TestCheckResourceAttr(subscriptionType+".run_completed", "publisher_inputs.runResultId", "Succeeded"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			subscriptionImportStep(subscriptionType+".agentqueue_created", "projectId"),
		},
	})
}

// TestAccServicehookSubscription_consumers covers the tfs events delivered to
// consumers other than webHooks, and the storage queue consumer for publishers
// other than pipelines (servicehook-117, -146).
func TestAccServicehookSubscription_consumers(t *testing.T) {
	projectID := SharedFixtureProjectID(t)
	hook := testutils.GenerateResourceName()
	tfsInputs := map[string]string{"projectId": projectID}
	queue := func(name, publisher, eventType string, publisherInputs map[string]string) subscriptionSpec {
		return subscriptionSpec{
			name: name, publisher: publisher, eventType: eventType,
			consumer: "azureStorageQueue", action: "enqueue",
			publisherInputs: publisherInputs,
			consumerInputs: map[string]string{
				"accountName": "acctest" + strings.ReplaceAll(hook[len(hook)-8:], "-", ""),
				"queueName":   "acctest-queue",
				"visiTimeout": "30",
				"ttl":         "3600",
			},
			secretInputs: map[string]string{"accountKey": strings.Repeat("a", 64)},
		}
	}
	slack := subscriptionSpec{
		name: "slack", publisher: "tfs", eventType: "git.pullrequest.created",
		consumer: "slack", action: "postMessageToChannel",
		publisherInputs: tfsInputs,
		consumerInputs:  map[string]string{"url": "https://hooks.slack.com/services/T0000000/B0000000/" + hook},
	}
	teams := subscriptionSpec{
		name: "teams", publisher: "tfs", eventType: "build.complete",
		consumer: "teams", action: "postMessageToTeam",
		publisherInputs: tfsInputs,
		consumerInputs:  map[string]string{"teamsUrl": "https://outlook.office.com/webhook/" + hook},
	}
	office365 := subscriptionSpec{
		name: "office365", publisher: "tfs", eventType: "workitem.updated",
		consumer: "office365", action: "postMessageToGroup",
		publisherInputs: tfsInputs,
		consumerInputs:  map[string]string{"officeConnectorUrl": "https://outlook.office.com/webhook/" + hook},
	}
	specs := []subscriptionSpec{
		slack, teams, office365,
		queue("queue_tfs", "tfs", "workitem.created", tfsInputs),
		queue("queue_agentqueue", "distributedtask", "agentqueue.created", tfsInputs),
		queue("queue_release", "rm", "ms.vss-release.release-created-event", nil),
	}
	config := subscriptionConfig(specs...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkEventTypes(map[string]string{
						"slack":            "git.pullrequest.created",
						"teams":            "build.complete",
						"office365":        "workitem.updated",
						"queue_tfs":        "workitem.created",
						"queue_agentqueue": "agentqueue.created",
						"queue_release":    "ms.vss-release.release-created-event",
					}),
					resource.TestCheckResourceAttr(subscriptionType+".queue_tfs", "consumer_inputs.visiTimeout", "30"),
					resource.TestCheckResourceAttr(subscriptionType+".queue_tfs", "consumer_inputs.ttl", "3600"),
					resource.TestCheckResourceAttr(subscriptionType+".queue_tfs", "sensitive_consumer_inputs.accountKey", strings.Repeat("a", 64)),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccServicehookSubscription_releaseHost covers the rm events, which only
// the release host serves, so the subscriptions go through the release-host
// service hooks client (servicehook-107 to -113, -157).
func TestAccServicehookSubscription_releaseHost(t *testing.T) {
	hook := testutils.GenerateResourceName()
	url := func(n string) string { return "https://example.com/" + hook + "/" + n }

	events := map[string]string{
		"approval_completed": "ms.vss-release.deployment-approval-completed-event",
		"approval_pending":   "ms.vss-release.deployment-approval-pending-event",
		"deployment_done":    "ms.vss-release.deployment-completed-event",
		"mi_pending":         "ms.vss-release.deployment-mi-pending-event",
		"deployment_started": "ms.vss-release.deployment-started-event",
		"release_abandoned":  "ms.vss-release.release-abandoned-event",
		"release_created":    "ms.vss-release.release-created-event",
	}
	names := make([]string, 0, len(events))
	for n := range events {
		names = append(names, n)
	}
	sort.Strings(names)
	specs := make([]subscriptionSpec, 0, len(names))
	for _, n := range names {
		specs = append(specs, webhookSpec(n, "rm", events[n], url(n), nil))
	}
	// A non-default filter on the completed-deployment event.
	filtered := webhookSpec("deployment_succeeded", "rm", "ms.vss-release.deployment-completed-event", url("succeeded"),
		map[string]string{"releaseEnvironmentStatus": "Succeeded"})
	specs = append(specs, filtered)
	wantEvents := map[string]string{"deployment_succeeded": filtered.eventType}
	for n, e := range events {
		wantEvents[n] = e
	}
	config := subscriptionConfig(specs...)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkEventTypes(wantEvents),
					resource.TestCheckResourceAttr(subscriptionType+".deployment_succeeded", "publisher_inputs.releaseEnvironmentStatus", "Succeeded"),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
			subscriptionImportStep(subscriptionType+".release_created", ""),
		},
	})
}

// externalPublisher describes a publisher that needs a real connection in the
// organisation, and the environment variables that name it.
type externalPublisher struct {
	publisher string
	eventType string
	// inputs maps a publisher input name to the environment variable that holds its value.
	inputs map[string]string
}

// testAccServicehookSubscriptionExternal runs a subscription of an external
// publisher against a webhook, skipping unless every environment variable that
// names its connection is set.
func testAccServicehookSubscriptionExternal(t *testing.T, p externalPublisher) {
	t.Helper()
	publisherInputs := map[string]string{}
	for input, env := range p.inputs {
		value := os.Getenv(env)
		if value == "" {
			t.Skipf("Skip test: %s not set (the %s publisher needs a real connection)", env, p.publisher)
		}
		publisherInputs[input] = value
	}
	hook := testutils.GenerateResourceName()
	spec := webhookSpec("external", p.publisher, p.eventType, "https://example.com/"+hook, publisherInputs)
	config := subscriptionConfig(spec)
	tfNode := subscriptionType + ".external"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkServicehookSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkEventTypes(map[string]string{"external": p.eventType}),
					resource.TestCheckResourceAttr(tfNode, "publisher_id", p.publisher),
				),
			},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

func TestAccServicehookSubscription_githubPush(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "github", eventType: "externalgit.push",
		inputs: map[string]string{"repo": "AZDO_TEST_GITHUB_REPO", "connectedServiceId": "AZDO_TEST_GITHUB_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_githubPullRequest(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "github", eventType: "externalgit.pullrequest",
		inputs: map[string]string{"repo": "AZDO_TEST_GITHUB_REPO", "connectedServiceId": "AZDO_TEST_GITHUB_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_githubIssueComment(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "github", eventType: "externalgit.issuecomment",
		inputs: map[string]string{"repo": "AZDO_TEST_GITHUB_REPO", "connectedServiceId": "AZDO_TEST_GITHUB_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_bitbucketPush(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "bitbucket", eventType: "externalgit.push",
		inputs: map[string]string{"repo": "AZDO_TEST_BITBUCKET_REPO", "connectedServiceId": "AZDO_TEST_BITBUCKET_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_bitbucketPullRequest(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "bitbucket", eventType: "externalgit.pullrequest",
		inputs: map[string]string{"repo": "AZDO_TEST_BITBUCKET_REPO", "connectedServiceId": "AZDO_TEST_BITBUCKET_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_jenkinsBuildCompleted(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "jenkins", eventType: "externalbuild.completed",
		inputs: map[string]string{"job.name": "AZDO_TEST_JENKINS_JOB", "job.result": "AZDO_TEST_JENKINS_JOB_RESULT", "connectedServiceId": "AZDO_TEST_JENKINS_CONNECTION_ID"},
	})
}

func TestAccServicehookSubscription_acrPush(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "azurecontainerregistry", eventType: "acr.push",
		inputs: map[string]string{
			"registry": "AZDO_TEST_ACR_REGISTRY", "location": "AZDO_TEST_ACR_LOCATION",
			"repository": "AZDO_TEST_ACR_REPOSITORY", "connectedServiceId": "AZDO_TEST_ACR_CONNECTION_ID",
		},
	})
}

func TestAccServicehookSubscription_dockerhubPush(t *testing.T) {
	testAccServicehookSubscriptionExternal(t, externalPublisher{
		publisher: "dockerhub", eventType: "dockerhub.push",
		inputs: map[string]string{"repo": "AZDO_TEST_DOCKERHUB_REPO", "connectedServiceId": "AZDO_TEST_DOCKERHUB_CONNECTION_ID"},
	})
}
