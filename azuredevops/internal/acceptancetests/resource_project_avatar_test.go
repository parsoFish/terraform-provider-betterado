//go:build (all || resource_project_avatar) && !exclude_resource_project_avatar

package acceptancetests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func projectAvatarDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// projectAvatarPNG returns a square single-colour PNG, base64 encoded, and the
// SHA-256 of its bytes.
func projectAvatarPNG(t *testing.T, c color.RGBA) (string, string) {
	t.Helper()
	const side = 128
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for x := 0; x < side; x++ {
		for y := 0; y < side; y++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encoding the test avatar: %v", err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return base64.StdEncoding.EncodeToString(buf.Bytes()), hex.EncodeToString(sum[:])
}

// TestAccProjectAvatar_basic sets an avatar on the shared fixture project and
// removes it again on destroy. The service serves no GET for the avatar, so the
// read-back is the hash in state and the project still resolving.
func TestAccProjectAvatar_basic(t *testing.T) {
	tf := "betterado_project_avatar.test"
	first, firstHash := projectAvatarPNG(t, color.RGBA{R: 200, G: 30, B: 30, A: 255})
	second, secondHash := projectAvatarPNG(t, color.RGBA{R: 30, G: 30, B: 200, A: 255})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             checkProjectAvatarProjectIntact,
		Steps: []resource.TestStep{
			{
				Config: hclProjectAvatar(first),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "image", first),
					resource.TestCheckResourceAttr(tf, "image_sha256", firstHash),
					resource.TestCheckResourceAttrPair(tf, "id", tf, "project_id"),
					checkProjectAvatarProjectResolves(tf),
				),
			},
			// Idempotency: re-plan must produce no diff.
			{
				Config:             hclProjectAvatar(first),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			// Update in place.
			{
				Config: hclProjectAvatar(second),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "image_sha256", secondHash),
					checkProjectAvatarProjectResolves(tf),
				),
			},
			// The image cannot be read back, so an import leaves it unset.
			{
				ResourceName:            tf,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"image", "image_sha256"},
			},
		},
	})
}

func checkProjectAvatarProjectResolves(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("resource %s not found in state", tfNode)
		}
		clients, err := projectAvatarDirectClient()
		if err != nil {
			return err
		}
		project, err := clients.CoreClient.GetProject(context.Background(), adocore.GetProjectArgs{ProjectId: converter.String(rs.Primary.ID)})
		if err != nil {
			return fmt.Errorf("reading the project: %w", err)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-resource-project-avatar",
			fmt.Sprintf("%s/_apis/projects/%s?api-version=7.1", orgURL, rs.Primary.ID), project)
		return nil
	}
}

// checkProjectAvatarProjectIntact: destroying the avatar must leave the project.
func checkProjectAvatarProjectIntact(s *terraform.State) error {
	clients, err := projectAvatarDirectClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_project_avatar" {
			continue
		}
		if _, err := clients.CoreClient.GetProject(context.Background(), adocore.GetProjectArgs{ProjectId: converter.String(rs.Primary.ID)}); err != nil {
			return fmt.Errorf("project %s is gone after the avatar was destroyed: %w", rs.Primary.ID, err)
		}
	}
	return nil
}

func hclProjectAvatar(imageBase64 string) string {
	return fmt.Sprintf(`
data "betterado_project" "fixture" {
  name = %[2]q
}

resource "betterado_project_avatar" "test" {
  project_id = data.betterado_project.fixture.id
  image      = %[1]q
}
`, imageBase64, SharedFixtureProjectName)
}
