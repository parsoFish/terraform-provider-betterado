//go:build (all || resource_notification_subscription) && !exclude_resource_notification_subscription

package acceptancetests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	notificationapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/notification"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

var regexpNotificationWorkItemURI = regexp.MustCompile(`^vstfs:///WorkItemTracking/WorkItem/\d+$`)

// notificationSubscriptionFilterAccArgs describes one subscription of the filter acceptance tests.
// Extra is HCL placed inside the subscription block; FollowTitles adds work items (named
// betterado_workitem.item0, item1, ...) in the shared fixture project, one per title; WithDataSource adds a data
// source that reads the subscription with includeFilterDetails.
type notificationSubscriptionFilterAccArgs struct {
	SubscriberID     string
	SubscriptionType string
	ChannelType      string
	Description      string
	Extra            string
	FollowTitles     []string
	WithDataSource   bool
}

func hclNotificationSubscriptionFilter(a notificationSubscriptionFilterAccArgs) string {
	var items strings.Builder
	for i, title := range a.FollowTitles {
		fmt.Fprintf(&items, `
resource "betterado_workitem" "item%[1]d" {
  title      = %[2]q
  project_id = data.betterado_project.test.id
  type       = "Issue"
}
`, i, title)
	}
	dataSource := ""
	if a.WithDataSource {
		dataSource = `
data "betterado_notification_subscription" "by_id" {
  id          = betterado_notification_subscription.test.id
  query_flags = ["includeFilterDetails"]
}
`
	}
	description := ""
	if a.Description != "" {
		description = fmt.Sprintf("description       = %q", a.Description)
	}
	return fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[1]q
}
%[2]s
resource "betterado_notification_subscription" "test" {
  project_id        = data.betterado_project.test.id
  subscription_type = %[3]q
  subscriber_id     = %[4]q
  channel_type      = %[5]q
  %[6]s
  %[7]s
}
%[8]s`, SharedFixtureProjectName, items.String(), a.SubscriptionType, a.SubscriberID, a.ChannelType, description, a.Extra, dataSource)
}

// notificationSubscriptionFilterAccInt reads a number the service omits when it is zero.
func notificationSubscriptionFilterAccInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// notificationSubscriptionFilterAccClauses renders filter_clause HCL for the given clauses.
func notificationSubscriptionFilterAccClauses(clauses ...string) string {
	return "filter_clause = [\n" + strings.Join(clauses, ",\n") + "\n]"
}

// TestAccNotificationSubscription_structuredFilter configures the criteria through filter_clause,
// filter_group, asserts them by REST read-back and idempotency, updates
// the clauses and drops the group, imports the subscription, and switches to the JSON spelling, where
// the service ignores a written group level and maximum.
func TestAccNotificationSubscription_structuredFilter(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	_, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription.test"
	dsNode := "data.betterado_notification_subscription.by_id"

	grouped := notificationSubscriptionFilterAccArgs{
		SubscriberID: subscriberID, SubscriptionType: "ms.vss-work.workitem-changed-event", ChannelType: "EmailHtml",
		Description: "betterado structured filter", WithDataSource: true,
		Extra: notificationSubscriptionFilterAccClauses(
			`{ field_name = "System.WorkItemType", value = "Bug" }`,
			`{ logical_operator = "And", field_name = "System.State", operator = "<>", value = "Closed" }`,
			`{ logical_operator = "And", field_name = "System.AreaPath", operator = "<>", value = "x", index = 3 }`,
		) + "\nfilter_group = [{ start = 2, end = 3 }, { start = 1, end = 3 }]",
	}
	flat := grouped
	flat.Extra = notificationSubscriptionFilterAccClauses(
		`{ field_name = "System.WorkItemType", operator = "<>", value = "Task" }`,
	)
	asJSON := grouped
	// Two groups that stand apart, written in reverse with a level and a maximum the service ignores.
	asJSON.Extra = `filter_criteria = "{\"clauses\":[{\"fieldName\":\"System.WorkItemType\",\"value\":\"Epic\"},` +
		`{\"logicalOperator\":\"Or\",\"fieldName\":\"System.WorkItemType\",\"value\":\"Feature\"},` +
		`{\"logicalOperator\":\"And\",\"fieldName\":\"System.State\",\"value\":\"New\"},` +
		`{\"logicalOperator\":\"Or\",\"fieldName\":\"System.State\",\"value\":\"Active\"}],` +
		`\"groups\":[{\"start\":3,\"end\":4,\"level\":1},{\"start\":1,\"end\":2,\"level\":1}],\"maxGroupLevel\":4}"`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscriptionFilter(grouped),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_clause.#", "3"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.field_name", "System.WorkItemType"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.operator", "="),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.index", "1"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.logical_operator", ""),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.1.operator", "<>"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.1.logical_operator", "And"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.1.index", "2"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.2.index", "3"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.#", "2"),
					// the service derives the levels and lists the innermost group first
					resource.TestCheckResourceAttr(tfNode, "filter_group.0.start", "2"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.0.end", "3"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.0.level", "0"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.1.start", "1"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.1.end", "3"),
					resource.TestCheckResourceAttr(tfNode, "filter_group.1.level", "1"),
					resource.TestCheckResourceAttr(tfNode, "filter_max_group_level", "1"),
					resource.TestCheckResourceAttrSet(tfNode, "filter_criteria"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						c := sub.Filter.Criteria
						switch {
						case c == nil || c.Clauses == nil || len(*c.Clauses) != 3:
							return fmt.Errorf("API criteria does not carry the three clauses: %+v", c)
						case (*c.Clauses)[1].Operator == nil || *(*c.Clauses)[1].Operator != "<>" || *(*c.Clauses)[1].LogicalOperator != "And":
							return fmt.Errorf("API clause 2 = %+v", (*c.Clauses)[1])
						case c.Groups == nil || len(*c.Groups) != 2 || notificationSubscriptionFilterAccInt((*c.Groups)[0].Start) != 2 || notificationSubscriptionFilterAccInt((*c.Groups)[0].Level) != 0 ||
							notificationSubscriptionFilterAccInt((*c.Groups)[1].Start) != 1 || notificationSubscriptionFilterAccInt((*c.Groups)[1].Level) != 1:
							return fmt.Errorf("API groups = %+v", c.Groups)
						case notificationSubscriptionFilterAccInt(c.MaxGroupLevel) != 1:
							return fmt.Errorf("API maxGroupLevel = %v, want 1", c.MaxGroupLevel)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
					// the data source reports the same filter
					resource.TestCheckResourceAttrPair(dsNode, "filter_criteria", tfNode, "filter_criteria"),
					resource.TestCheckResourceAttrPair(dsNode, "filter_clause.#", tfNode, "filter_clause.#"),
					resource.TestCheckResourceAttrPair(dsNode, "filter_clause.1.operator", tfNode, "filter_clause.1.operator"),
					resource.TestCheckResourceAttrPair(dsNode, "filter_group.0.start", tfNode, "filter_group.0.start"),
					resource.TestCheckResourceAttrPair(dsNode, "filter_max_group_level", tfNode, "filter_max_group_level"),
				),
			},
			{Config: hclNotificationSubscriptionFilter(grouped), PlanOnly: true, ExpectNonEmptyPlan: false},
			// Update: one clause, no group.
			{
				Config: hclNotificationSubscriptionFilter(flat),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_clause.#", "1"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.value", "Task"),
					resource.TestCheckResourceAttr(tfNode, "filter_clause.0.operator", "<>"),
					resource.TestCheckNoResourceAttr(tfNode, "filter_group.#"),
					resource.TestCheckResourceAttr(tfNode, "filter_max_group_level", "0"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						c := sub.Filter.Criteria
						if c == nil || c.Clauses == nil || len(*c.Clauses) != 1 || (c.Groups != nil && len(*c.Groups) != 0) {
							return fmt.Errorf("API criteria after the update = %+v", c)
						}
						return nil
					}),
				),
			},
			{Config: hclNotificationSubscriptionFilter(flat), PlanOnly: true, ExpectNonEmptyPlan: false},
			// An import reads the criteria into filter_criteria; the structured lists are configuration only.
			{
				Config:                  hclNotificationSubscriptionFilter(flat),
				ResourceName:            tfNode,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"filter_clause", "filter_group"},
			},
			// The JSON spelling of the same value reports the structured form.
			{
				Config: hclNotificationSubscriptionFilter(asJSON),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(tfNode, "filter_clause.#"),
					resource.TestCheckNoResourceAttr(tfNode, "filter_group.#"),
					resource.TestCheckResourceAttr(tfNode, "filter_max_group_level", "0"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						c := sub.Filter.Criteria
						// the service lists the groups by position and derives their levels and the maximum
						if c == nil || c.Clauses == nil || len(*c.Clauses) != 4 || c.Groups == nil || len(*c.Groups) != 2 ||
							notificationSubscriptionFilterAccInt((*c.Groups)[0].Start) != 1 || notificationSubscriptionFilterAccInt((*c.Groups)[0].Level) != 0 ||
							notificationSubscriptionFilterAccInt((*c.Groups)[1].Start) != 3 || notificationSubscriptionFilterAccInt((*c.Groups)[1].Level) != 0 ||
							notificationSubscriptionFilterAccInt(c.MaxGroupLevel) != 0 {
							return fmt.Errorf("API criteria = %+v", c)
						}
						return nil
					}),
				),
			},
			{Config: hclNotificationSubscriptionFilter(asJSON), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// TestAccNotificationSubscription_actorFilter subscribes with an Actor filter: roles are included and
// excluded, updated in place, imported, and dropped again by switching back to an Expression filter.
func TestAccNotificationSubscription_actorFilter(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	_, subscriberID := resolveNotificationSubscriberDirect(t)
	tfNode := "betterado_notification_subscription.test"
	base := notificationSubscriptionFilterAccArgs{
		SubscriberID: subscriberID, SubscriptionType: "ms.vss-work.workitem-changed-event", ChannelType: "EmailHtml",
		Description: "betterado actor filter",
		Extra:       "filter_type = \"Actor\"\nfilter_inclusions = [\"Assigned To\"]",
	}
	updated := base
	updated.Extra = "filter_type = \"Actor\"\nfilter_inclusions = [\"Assigned To\", \"Created By\"]\nfilter_exclusions = [\"Changed By\"]"
	expression := base
	expression.Extra = "filter_type = \"Expression\""

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			{
				Config: hclNotificationSubscriptionFilter(base),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_type", "Actor"),
					resource.TestCheckResourceAttr(tfNode, "filter_inclusions.#", "1"),
					resource.TestCheckTypeSetElemAttr(tfNode, "filter_inclusions.*", "Assigned To"),
					resource.TestCheckResourceAttr(tfNode, "filter_exclusions.#", "0"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						f := sub.Filter
						if f == nil || f.Type == nil || *f.Type != "Actor" || f.Inclusions == nil || len(*f.Inclusions) != 1 || (*f.Inclusions)[0] != "Assigned To" {
							return fmt.Errorf("API filter = %+v, want an Actor filter that includes Assigned To", f)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
			{Config: hclNotificationSubscriptionFilter(base), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclNotificationSubscriptionFilter(updated),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_inclusions.#", "2"),
					resource.TestCheckTypeSetElemAttr(tfNode, "filter_inclusions.*", "Created By"),
					resource.TestCheckResourceAttr(tfNode, "filter_exclusions.#", "1"),
					resource.TestCheckTypeSetElemAttr(tfNode, "filter_exclusions.*", "Changed By"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						f := sub.Filter
						if f == nil || f.Inclusions == nil || len(*f.Inclusions) != 2 || f.Exclusions == nil || len(*f.Exclusions) != 1 || (*f.Exclusions)[0] != "Changed By" {
							return fmt.Errorf("API filter after the update = %+v", f)
						}
						return nil
					}),
				),
			},
			{Config: hclNotificationSubscriptionFilter(updated), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config:            hclNotificationSubscriptionFilter(updated),
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// An Expression filter has no roles: the service drops them.
			{
				Config: hclNotificationSubscriptionFilter(expression),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_type", "Expression"),
					resource.TestCheckNoResourceAttr(tfNode, "filter_inclusions.#"),
					resource.TestCheckNoResourceAttr(tfNode, "filter_exclusions.#"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Filter == nil || sub.Filter.Inclusions != nil && len(*sub.Filter.Inclusions) != 0 {
							return fmt.Errorf("API filter still carries roles: %+v", sub.Filter)
						}
						return nil
					}),
				),
			},
			{Config: hclNotificationSubscriptionFilter(expression), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// resolveNotificationSelfIdentityDirect returns the identity ID of the identity the live tests run as
// (the authenticated user of the connection data): the service only lets an identity follow an
// artifact for itself. It issues a GET only.
func resolveNotificationSelfIdentityDirect(t *testing.T) string {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	req, err := http.NewRequest(http.MethodGet, orgURL+"/_apis/connectionData?api-version=7.1-preview", nil)
	if err != nil {
		t.Fatalf("resolveNotificationSelfIdentityDirect: building the request: %v", err)
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("resolveNotificationSelfIdentityDirect: GET connectionData: %v", err)
	}
	defer resp.Body.Close()
	var data struct {
		AuthenticatedUser struct {
			ID string `json:"id"`
		} `json:"authenticatedUser"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&data) != nil || data.AuthenticatedUser.ID == "" {
		t.Fatalf("resolveNotificationSelfIdentityDirect: connectionData answered %d without an authenticated user", resp.StatusCode)
	}
	return data.AuthenticatedUser.ID
}

// TestAccNotificationSubscription_followArtifact follows a work item with an Artifact filter: the
// artifact id and type are set, the service fills in the URI, a description update is applied in
// place (the filter of a follow subscription cannot be updated), the subscription is imported, and
// following a different work item replaces it.
func TestAccNotificationSubscription_followArtifact(t *testing.T) {
	testutils.LockSharedObjects(t)
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping live acceptance test")
	}
	selfID := resolveNotificationSelfIdentityDirect(t)
	tfNode := "betterado_notification_subscription.test"
	titles := []string{testutils.GenerateResourceName(), testutils.GenerateResourceName()}
	follow := func(item int, description string) notificationSubscriptionFilterAccArgs {
		return notificationSubscriptionFilterAccArgs{
			SubscriberID: selfID, SubscriptionType: "", ChannelType: "User", Description: description, FollowTitles: titles,
			Extra: fmt.Sprintf("filter_type = \"Artifact\"\nfilter_artifact_id = betterado_workitem.item%d.id\nfilter_artifact_type = \"WorkItem\"", item),
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkNotificationSubscriptionDestroyed,
		Steps: []resource.TestStep{
			// The service refuses a write that carries the URI, so the attribute is read-only.
			{
				Config: hclNotificationSubscriptionFilter(notificationSubscriptionFilterAccArgs{
					SubscriberID: selfID, SubscriptionType: "", ChannelType: "User", Description: "follow by uri", FollowTitles: titles,
					Extra: "filter_type = \"Artifact\"\nfilter_artifact_uri = \"vstfs:///WorkItemTracking/WorkItem/1\"",
				}),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`filter_artifact_uri`),
			},
			{
				Config: hclNotificationSubscriptionFilter(follow(0, "follow the first item")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "filter_type", "Artifact"),
					resource.TestCheckResourceAttr(tfNode, "subscription_type", ""),
					resource.TestCheckResourceAttrPair(tfNode, "filter_artifact_id", "betterado_workitem.item0", "id"),
					resource.TestCheckResourceAttr(tfNode, "filter_artifact_type", "WorkItem"),
					resource.TestMatchResourceAttr(tfNode, "filter_artifact_uri", regexpNotificationWorkItemURI),
					resource.TestCheckNoResourceAttr(tfNode, "filter_criteria"),
					checkNotificationSubscriptionStateAndAPI(tfNode, func(attrs map[string]string, sub *notificationapi.NotificationSubscription) error {
						f := sub.Filter
						if f == nil || f.Type == nil || *f.Type != "Artifact" || f.ArtifactId == nil || *f.ArtifactId != attrs["filter_artifact_id"] ||
							f.ArtifactType == nil || *f.ArtifactType != "WorkItem" || f.ArtifactUri == nil || *f.ArtifactUri != attrs["filter_artifact_uri"] {
							return fmt.Errorf("API filter = %+v does not match state %v", f, attrs)
						}
						return nil
					}),
					checkNotificationSubscriptionComputedMatchesAPI(tfNode),
				),
			},
			{Config: hclNotificationSubscriptionFilter(follow(0, "follow the first item")), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: hclNotificationSubscriptionFilter(follow(0, "follow the first item (updated)")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfNode, "description", "follow the first item (updated)"),
					resource.TestCheckResourceAttrPair(tfNode, "filter_artifact_id", "betterado_workitem.item0", "id"),
					checkNotificationSubscriptionAPI(tfNode, func(sub *notificationapi.NotificationSubscription) error {
						if sub.Description == nil || *sub.Description != "follow the first item (updated)" || sub.Filter == nil || *sub.Filter.Type != "Artifact" {
							return fmt.Errorf("API subscription after the update = %+v", sub)
						}
						return nil
					}),
				),
			},
			{Config: hclNotificationSubscriptionFilter(follow(0, "follow the first item (updated)")), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config:            hclNotificationSubscriptionFilter(follow(0, "follow the first item (updated)")),
				ResourceName:      tfNode,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Following another artifact is another subscription.
			{
				Config: hclNotificationSubscriptionFilter(follow(1, "follow the second item")),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(tfNode, plancheck.ResourceActionReplace),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tfNode, "filter_artifact_id", "betterado_workitem.item1", "id"),
				),
			},
			{Config: hclNotificationSubscriptionFilter(follow(1, "follow the second item")), PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}
