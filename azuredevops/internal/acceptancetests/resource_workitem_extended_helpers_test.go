//go:build (all || resource_workitem) && !exclude_resource_workitem

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// workItemExtAuthenticatedUser returns the unique name of the identity the personal
// access token belongs to, read with a GET of connectionData. The test skips when it
// cannot be determined.
func workItemExtAuthenticatedUser(t *testing.T) string {
	t.Helper()
	orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
	pat := os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")
	req, err := http.NewRequest(http.MethodGet, orgURL+"/_apis/connectionData", nil)
	if err != nil {
		t.Fatalf("building connectionData request: %v", err)
	}
	req.SetBasicAuth("", pat)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("reading connectionData: %v", err)
	}
	defer resp.Body.Close()
	var body struct {
		AuthenticatedUser struct {
			Properties map[string]struct {
				Value interface{} `json:"$value"`
			} `json:"properties"`
		} `json:"authenticatedUser"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decoding connectionData: %v", err)
	}
	name, _ := body.AuthenticatedUser.Properties["Account"].Value.(string)
	if name == "" {
		t.Skip("the unique name of the authenticated identity could not be determined")
	}
	return name
}

// workItemExtGet reads the work item of a resource in state straight from the service.
func workItemExtGet(s *terraform.State, tfNode string) (*workitemtracking.WorkItem, error) {
	res, ok := s.RootModule().Resources[tfNode]
	if !ok {
		return nil, fmt.Errorf("%s not found in state", tfNode)
	}
	id, err := strconv.Atoi(res.Primary.ID)
	if err != nil {
		return nil, err
	}
	clients, err := getWIDirectClient()
	if err != nil {
		return nil, err
	}
	projectID := res.Primary.Attributes["project_id"]
	expand := workitemtracking.WorkItemExpandValues.All
	return clients.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{
		Project: &projectID, Id: &id, Expand: &expand,
	})
}

// workItemExtCheckRelations asserts the relations the service holds for a work item.
func workItemExtCheckRelations(tfNode string, check func(rels []workitemtracking.WorkItemRelation) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		wi, err := workItemExtGet(s, tfNode)
		if err != nil {
			return err
		}
		var rels []workitemtracking.WorkItemRelation
		if wi.Relations != nil {
			rels = *wi.Relations
		}
		return check(rels)
	}
}

// workItemExtCountRel counts the relations of one type, optionally with a comment.
func workItemExtCountRel(rels []workitemtracking.WorkItemRelation, rel, comment string) int {
	n := 0
	for _, r := range rels {
		if r.Rel == nil || *r.Rel != rel {
			continue
		}
		if comment != "" {
			if r.Attributes == nil {
				continue
			}
			if c, _ := (*r.Attributes)["comment"].(string); c != comment {
				continue
			}
		}
		n++
	}
	return n
}

// workItemExtRemember stores the value of an attribute for a later step to compare.
func workItemExtRemember(tfNode, attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		*into = res.Primary.Attributes[attr]
		return nil
	}
}

// workItemExtCheckBoardFields asserts the computed board attributes equal what the service holds.
func workItemExtCheckBoardFields(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		wi, err := workItemExtGet(s, tfNode)
		if err != nil {
			return err
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		for attr, field := range map[string]string{
			"board_column": "System.BoardColumn", "board_lane": "System.BoardLane", "board_column_done": "System.BoardColumnDone",
		} {
			held, present := (*wi.Fields)[field]
			got, set := attrs[attr]
			if !present {
				if set {
					return fmt.Errorf("%s is %q but the service holds no %s", attr, got, field)
				}
				continue
			}
			if want := fmt.Sprintf("%v", held); got != want {
				return fmt.Errorf("%s is %q, the service holds %q", attr, got, want)
			}
		}
		return nil
	}
}

// workItemExtChanged asserts the attribute differs from a remembered value.
func workItemExtChanged(tfNode, attr string, before *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		got := s.RootModule().Resources[tfNode].Primary.Attributes[attr]
		if got == "" || got == *before {
			return fmt.Errorf("%s.%s is %q, expected a value different from %q", tfNode, attr, got, *before)
		}
		return nil
	}
}

// workItemExtCheckDestroyed checks every betterado_workitem of the state is gone,
// and with permanent set that it is gone from the recycle bin too.
func workItemExtCheckDestroyed(permanent bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := getWIDirectClient()
		if err != nil {
			return err
		}
		for _, res := range s.RootModule().Resources {
			if res.Type != "betterado_workitem" {
				continue
			}
			id, err := strconv.Atoi(res.Primary.ID)
			if err != nil {
				return err
			}
			projectID := res.Primary.Attributes["project_id"]
			err = testutils.EventuallyGone(func() error {
				if _, err := clients.WorkItemTrackingClient.GetWorkItem(context.Background(), workitemtracking.GetWorkItemArgs{Project: &projectID, Id: &id}); err == nil {
					return fmt.Errorf("work item %d still exists", id)
				} else if !utils.ResponseWasNotFound(err) {
					return err
				}
				if !permanent {
					return nil
				}
				if _, err := clients.WorkItemTrackingClient.GetDeletedWorkItem(context.Background(), workitemtracking.GetDeletedWorkItemArgs{Project: &projectID, Id: &id}); err == nil {
					return fmt.Errorf("work item %d is still in the recycle bin", id)
				} else if !utils.ResponseWasNotFound(err) {
					return err
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func workItemExtConfig(body string) string {
	return sharedProjectDataSource() + body
}

// workItemExtCheckComment asserts that the comment attributes equal what the service
// holds: comment_count is System.CommentCount and comment_version_ref is the
// commentVersionRef of the current revision, with every member set.
func workItemExtCheckComment(tfNode string, wantCount int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		wi, err := workItemExtGet(s, tfNode)
		if err != nil {
			return err
		}
		if wi.Fields == nil {
			return fmt.Errorf("the service returned no fields")
		}
		held, ok := (*wi.Fields)["System.CommentCount"]
		if !ok {
			return fmt.Errorf("the service holds no System.CommentCount")
		}
		if got := fmt.Sprintf("%v", held); got != strconv.Itoa(wantCount) {
			return fmt.Errorf("the service holds System.CommentCount %s, expected %d", got, wantCount)
		}
		ref := wi.CommentVersionRef
		if ref == nil || ref.CommentId == nil || ref.Version == nil || ref.Url == nil {
			return fmt.Errorf("the service returned no complete commentVersionRef after a comment was added: %+v", ref)
		}
		attrs := s.RootModule().Resources[tfNode].Primary.Attributes
		for attr, want := range map[string]string{
			"comment_count":                  strconv.Itoa(wantCount),
			"comment_version_ref.comment_id": strconv.Itoa(*ref.CommentId),
			"comment_version_ref.version":    strconv.Itoa(*ref.Version),
			"comment_version_ref.url":        *ref.Url,
		} {
			if got := attrs[attr]; got != want {
				return fmt.Errorf("%s is %q, the service holds %q", attr, got, want)
			}
		}
		return nil
	}
}

// workItemExtCommentConfig adds a comment to the work item through System.History.
func workItemExtCommentConfig(title, comment string) string {
	return workItemExtConfig(fmt.Sprintf(`
resource "betterado_workitem" "test" {
  title                  = %[1]q
  project_id             = data.betterado_project.test.id
  type                   = "Issue"
  additional_fields_json = jsonencode({ "System.History" = %[2]q })
}
`, title, comment))
}
