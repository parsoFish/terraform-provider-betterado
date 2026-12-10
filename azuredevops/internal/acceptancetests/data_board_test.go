//go:build (all || data_board) && !exclude_data_board

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// TestAccBoardDataSource_boards reads the Stories and Features boards of the
// fixture project's default team, once by name and once by the id the first
// read returned, and asserts every attribute against the service's own answer.
// A team created by the test cannot be used: until a backlog iteration is
// chosen for it the service refuses every board read (TF400497).
func TestAccBoardDataSource_boards(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	stories := "data.betterado_board.stories"
	byID := "data.betterado_board.by_id"
	features := "data.betterado_board.features"
	config := hclBoardDataSource(projectID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(stories, "name", "Stories"),
					resource.TestMatchResourceAttr(stories, "id", regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)),
					resource.TestCheckResourceAttrSet(stories, "revision"),
					resource.TestCheckResourceAttr(stories, "can_edit", "true"),
					resource.TestCheckResourceAttrSet(stories, "is_valid"),
					resource.TestCheckResourceAttrSet(stories, "allowed_mappings.%"),
					resource.TestMatchResourceAttr(stories, "fields.column_field_reference_name", regexp.MustCompile(`^WEF_[0-9A-F]+_Kanban\.Column$`)),
					resource.TestMatchResourceAttr(stories, "fields.row_field_reference_name", regexp.MustCompile(`^WEF_[0-9A-F]+_Kanban\.Lane$`)),
					resource.TestMatchResourceAttr(stories, "fields.done_field_reference_name", regexp.MustCompile(`^WEF_[0-9A-F]+_Kanban\.Column\.Done$`)),
					resource.TestCheckResourceAttrSet(stories, "columns.0.id"),
					resource.TestCheckResourceAttrSet(stories, "columns.0.name"),
					resource.TestCheckResourceAttr(stories, "columns.0.column_type", "incoming"),
					resource.TestCheckResourceAttrSet(stories, "columns.0.item_limit"),
					resource.TestCheckResourceAttrSet(stories, "columns.0.state_mappings.%"),
					resource.TestCheckResourceAttrSet(stories, "rows.0.id"),
					resource.TestCheckResourceAttr(features, "name", "Features"),
					resource.TestCheckResourceAttrPair(byID, "id", stories, "id"),
					resource.TestCheckResourceAttrPair(byID, "name", stories, "name"),
					resource.TestCheckResourceAttrPair(byID, "revision", stories, "revision"),
					resource.TestCheckResourceAttrPair(byID, "columns.#", stories, "columns.#"),
					checkBoardDataSourceMatchesService(stories),
					checkBoardDataSourceMatchesService(byID),
					checkBoardDataSourceMatchesService(features),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccBoardDataSource_unknownBoard asks for a board the team does not have
// and expects the service's refusal as an error.
func TestAccBoardDataSource_unknownBoard(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests skipped unless TF_ACC is set")
	}
	projectID := ResolveFixtureProjectID(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "betterado_team" "default" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_board" "missing" {
  project_id = %[1]q
  team_id    = data.betterado_team.default.id
  name       = "NoSuchBoard"
}
`, projectID, SharedFixtureProjectName+" Team"),
				ExpectError: regexp.MustCompile(`(?s)reading board.*NoSuchBoard`),
			},
		},
	})
}

func hclBoardDataSource(projectID string) string {
	return fmt.Sprintf(`
data "betterado_team" "test" {
  project_id = %[1]q
  name       = %[2]q
}

data "betterado_board" "stories" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  name       = "Stories"
}

data "betterado_board" "by_id" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  id         = data.betterado_board.stories.id
}

data "betterado_board" "features" {
  project_id = data.betterado_team.test.project_id
  team_id    = data.betterado_team.test.id
  name       = "Features"
}
`, projectID, SharedFixtureProjectName+" Team")
}

// checkBoardDataSourceMatchesService compares every attribute of the data source with
// what the service returns for the same board, and captures the response as
// live evidence.
func checkBoardDataSourceMatchesService(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("data source %s not found in state", tfNode)
		}
		attrs := rs.Primary.Attributes
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building the client: %w", err)
		}
		board, err := clients.WorkClient.GetBoard(context.Background(), adowork.GetBoardArgs{
			Project: converter.String(attrs["project_id"]),
			Team:    converter.String(attrs["team_id"]),
			Id:      converter.String(attrs["id"]),
		})
		if err != nil {
			return fmt.Errorf("reading board %s: %w", attrs["id"], err)
		}
		if board == nil || board.Id == nil {
			return fmt.Errorf("the service returned no board %s", attrs["id"])
		}
		if tfNode == "data.betterado_board.stories" {
			url := fmt.Sprintf("%s/%s/%s/_apis/work/boards/%s?api-version=7.1-preview.1",
				os.Getenv("AZDO_ORG_SERVICE_URL"), attrs["project_id"], attrs["team_id"], attrs["id"])
			_ = testutils.CaptureLiveEvidence("acceptance-data-board", url, board)
		}

		want := map[string]string{"id": board.Id.String()}
		if board.Name != nil {
			want["name"] = *board.Name
		}
		if board.Revision != nil {
			want["revision"] = strconv.Itoa(*board.Revision)
		}
		if board.CanEdit != nil {
			want["can_edit"] = strconv.FormatBool(*board.CanEdit)
		}
		if board.IsValid != nil {
			want["is_valid"] = strconv.FormatBool(*board.IsValid)
		}
		if board.AllowedMappings != nil {
			want["allowed_mappings.%"] = strconv.Itoa(len(*board.AllowedMappings))
			for colType, byWit := range *board.AllowedMappings {
				want[fmt.Sprintf("allowed_mappings.%s.%%", colType)] = strconv.Itoa(len(byWit))
				for wit, states := range byWit {
					want[fmt.Sprintf("allowed_mappings.%s.%s.#", colType, wit)] = strconv.Itoa(len(states))
					for i, st := range states {
						want[fmt.Sprintf("allowed_mappings.%s.%s.%d", colType, wit, i)] = st
					}
				}
			}
		}
		if board.Fields != nil {
			if board.Fields.ColumnField != nil && board.Fields.ColumnField.ReferenceName != nil {
				want["fields.column_field_reference_name"] = *board.Fields.ColumnField.ReferenceName
			}
			if board.Fields.RowField != nil && board.Fields.RowField.ReferenceName != nil {
				want["fields.row_field_reference_name"] = *board.Fields.RowField.ReferenceName
			}
			if board.Fields.DoneField != nil && board.Fields.DoneField.ReferenceName != nil {
				want["fields.done_field_reference_name"] = *board.Fields.DoneField.ReferenceName
			}
		}
		if board.Columns != nil {
			want["columns.#"] = strconv.Itoa(len(*board.Columns))
			for i, c := range *board.Columns {
				p := fmt.Sprintf("columns.%d.", i)
				if c.Id != nil {
					want[p+"id"] = c.Id.String()
				}
				if c.Name != nil {
					want[p+"name"] = *c.Name
				}
				if c.ColumnType != nil {
					want[p+"column_type"] = string(*c.ColumnType)
				}
				if c.ItemLimit != nil {
					want[p+"item_limit"] = strconv.Itoa(*c.ItemLimit)
				}
				if c.IsSplit != nil {
					want[p+"is_split"] = strconv.FormatBool(*c.IsSplit)
				}
				if c.Description != nil {
					want[p+"description"] = *c.Description
				}
				if c.StateMappings != nil {
					want[p+"state_mappings.%"] = strconv.Itoa(len(*c.StateMappings))
					keys := make([]string, 0, len(*c.StateMappings))
					for k := range *c.StateMappings {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						want[p+"state_mappings."+k] = (*c.StateMappings)[k]
					}
				}
			}
		}
		if board.Rows != nil {
			want["rows.#"] = strconv.Itoa(len(*board.Rows))
			for i, r := range *board.Rows {
				p := fmt.Sprintf("rows.%d.", i)
				if r.Id != nil {
					want[p+"id"] = r.Id.String()
				}
				if r.Name != nil {
					want[p+"name"] = *r.Name
				}
				if r.Color != nil {
					want[p+"color"] = *r.Color
				}
			}
		}
		for k, v := range want {
			if attrs[k] != v {
				return fmt.Errorf("%s: %s is %q, the service says %q", tfNode, k, attrs[k], v)
			}
		}
		return nil
	}
}
