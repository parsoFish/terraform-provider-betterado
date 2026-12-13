//go:build (all || data_graph_avatar) && !exclude_data_graph_avatar

package acceptancetests

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// TestAccGraphAvatarDataSource_renditions reads the avatar of the identity the
// test credentials authenticate as in each rendition and in both wire formats.
// It changes nothing. It runs serially so it never overlaps the resource test,
// which changes the same subject's avatar.
func TestAccGraphAvatarDataSource_renditions(t *testing.T) {
	testutils.LockSharedObjects(t)
	descriptor := graphAvatarOwnDescriptor(t)
	tfDefault, tfSmall, tfLarge := "data.betterado_graph_avatar.default", "data.betterado_graph_avatar.small", "data.betterado_graph_avatar.large"
	tfPNG := "data.betterado_graph_avatar.medium_png"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclGraphAvatarDataSource(descriptor),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tfDefault, "subject_descriptor", descriptor),
					resource.TestCheckResourceAttr(tfDefault, "size", "medium"),
					resource.TestCheckResourceAttr(tfDefault, "id", descriptor+"/medium"),
					resource.TestCheckResourceAttrSet(tfDefault, "image"),
					resource.TestCheckResourceAttrSet(tfDefault, "time_stamp"),
					resource.TestCheckResourceAttrSet(tfDefault, "is_auto_generated"),
					resource.TestCheckResourceAttr(tfSmall, "size", "small"),
					resource.TestCheckResourceAttr(tfLarge, "size", "large"),
					graphAvatarCheckRenditionsDiffer(tfSmall, tfLarge),
					// The raw form carries the same bytes as the JSON form.
					resource.TestCheckResourceAttr(tfPNG, "size", "medium"),
					resource.TestCheckResourceAttrPair(tfPNG, "image", tfDefault, "image"),
					resource.TestCheckNoResourceAttr(tfPNG, "time_stamp"),
					resource.TestCheckNoResourceAttr(tfPNG, "is_auto_generated"),
					graphAvatarCheckIsPNG(tfPNG),
				),
			},
		},
	})
}

func graphAvatarCheckRenditionsDiffer(small, large string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		a, b := s.RootModule().Resources[small], s.RootModule().Resources[large]
		if a == nil || b == nil {
			return fmt.Errorf("data sources %s and %s must be in state", small, large)
		}
		if a.Primary.Attributes["image"] == b.Primary.Attributes["image"] {
			return fmt.Errorf("the small and large renditions are the same image")
		}
		return nil
	}
}

func graphAvatarCheckIsPNG(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs := s.RootModule().Resources[name]
		if rs == nil {
			return fmt.Errorf("data source %s must be in state", name)
		}
		raw, err := base64.StdEncoding.DecodeString(rs.Primary.Attributes["image"])
		if err != nil {
			return fmt.Errorf("image is not base64: %w", err)
		}
		if len(raw) < 8 || string(raw[1:4]) != "PNG" {
			return fmt.Errorf("image is not a PNG")
		}
		return nil
	}
}

func hclGraphAvatarDataSource(descriptor string) string {
	return fmt.Sprintf(`
data "betterado_graph_avatar" "default" {
  subject_descriptor = "%[1]s"
}

data "betterado_graph_avatar" "small" {
  subject_descriptor = "%[1]s"
  size               = "small"
}

data "betterado_graph_avatar" "large" {
  subject_descriptor = "%[1]s"
  size               = "large"
}

data "betterado_graph_avatar" "medium_png" {
  subject_descriptor = "%[1]s"
  size               = "medium"
  format             = "png"
}
`, descriptor)
}
