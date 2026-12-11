//go:build (all || data_profile_avatar) && !exclude_data_profile_avatar

package acceptancetests

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/profileavatar"
)

// TestAccDataProfileAvatar reads the signed-in user's avatar. It only reads: no
// value of the profile is asserted beyond being set.
func TestAccDataProfileAvatar(t *testing.T) {
	const addr = "data.betterado_profile_avatar.me"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_profile_avatar" "me" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "me"),
					resource.TestCheckResourceAttr(addr, "profile_id", "me"),
					resource.TestCheckResourceAttr(addr, "size", "medium"),
					resource.TestCheckResourceAttr(addr, "format", "base64"),
					resource.TestCheckResourceAttrSet(addr, "value"),
					resource.TestCheckResourceAttrSet(addr, "is_auto_generated"),
					resource.TestCheckResourceAttrSet(addr, "time_stamp"),
					checkProfileAvatarReadsBack(t),
				),
			},
			{
				Config:             `data "betterado_profile_avatar" "me" {}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: `
data "betterado_profile_avatar" "me" {
  size   = "small"
  format = "png"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "size", "small"),
					resource.TestCheckResourceAttr(addr, "format", "png"),
					resource.TestCheckResourceAttrSet(addr, "value"),
					resource.TestCheckResourceAttrSet(addr, "is_auto_generated"),
				),
			},
		},
	})
}

// checkProfileAvatarReadsBack reads the avatar of the signed-in user straight from the API and fails when it cannot be read.
func checkProfileAvatarReadsBack(t testing.TB) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if _, err := profileAvatarLiveClient(t).GetAvatar(context.Background(), profileavatar.GetAvatarArgs{}); err != nil {
			return err
		}
		return nil
	}
}
