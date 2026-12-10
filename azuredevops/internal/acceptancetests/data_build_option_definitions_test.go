//go:build (all || data_build_option_definitions) && !exclude_data_build_option_definitions

package acceptancetests

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

func hclBuildOptionDefinitions(name string) string {
	filter := ""
	if name != "" {
		filter = fmt.Sprintf("\n  name       = %q", name)
	}
	return build05AccProjectHCL() + fmt.Sprintf(`
data "betterado_build_option_definitions" "test" {
  project_id = data.betterado_project.fixture.id%s
}
`, filter)
}

// TestAccBuildOptionDefinitionsDataSource_basic reads the build option catalogue and compares every
// option, group and input with the API's own answer, then narrows it by name and checks that a
// name no option carries fails.
func TestAccBuildOptionDefinitionsDataSource_basic(t *testing.T) {
	build05AccEnabled(t)
	tf := "data.betterado_build_option_definitions.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: hclBuildOptionDefinitions(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(tf, "id"),
					resource.TestCheckResourceAttrSet(tf, "options.0.id"),
					resource.TestCheckResourceAttrSet(tf, "options.0.name"),
					checkBuildOptionDefinitionsMatchAPI(tf),
				),
			},
			{
				Config:             hclBuildOptionDefinitions(""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: hclBuildOptionDefinitions("Create work item on failure"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "options.#", "1"),
					resource.TestCheckResourceAttr(tf, "options.0.name", "Create work item on failure"),
					resource.TestCheckResourceAttr(tf, "options.0.id", "a9db38f9-9fdc-478c-b0f9-464221e58316"),
				),
			},
			{
				Config:      hclBuildOptionDefinitions("no-such-option"),
				ExpectError: regexp.MustCompile(`(?s)Build option not found.*no-such-option`),
			},
		},
	})
}

// checkBuildOptionDefinitionsMatchAPI compares the data source with GetBuildOptionDefinitions.
func checkBuildOptionDefinitionsMatchAPI(tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return err
		}
		want, err := clients.BuildClient.GetBuildOptionDefinitions(context.Background(), build.GetBuildOptionDefinitionsArgs{
			Project: converter.String(SharedFixtureProjectName),
		})
		if err != nil {
			return fmt.Errorf("reading the build option definitions: %w", err)
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-build-option-definitions",
			build05AccOrgURL()+"/"+SharedFixtureProjectName+"/_apis/build/options?api-version=7.1", want)
		if want == nil || len(*want) == 0 {
			return fmt.Errorf("the API lists no build options")
		}
		if err := build05AccCheckAttr(s, tfNode, "options.#", strconv.Itoa(len(*want))); err != nil {
			return err
		}
		for i, o := range *want {
			prefix := fmt.Sprintf("options.%d.", i)
			if o.Id == nil || o.Name == nil {
				return fmt.Errorf("the API option %d has no id or name", i)
			}
			pairs := map[string]string{"id": o.Id.String(), "name": *o.Name}
			if o.Description != nil {
				pairs["description"] = *o.Description
			}
			if o.Ordinal != nil {
				pairs["ordinal"] = strconv.Itoa(*o.Ordinal)
			}
			if o.Inputs != nil {
				pairs["inputs.#"] = strconv.Itoa(len(*o.Inputs))
				for j, in := range *o.Inputs {
					ip := fmt.Sprintf("inputs.%d.", j)
					if in.Name != nil {
						pairs[ip+"name"] = *in.Name
					}
					if in.Label != nil {
						pairs[ip+"label"] = *in.Label
					}
					if in.DefaultValue != nil {
						pairs[ip+"default_value"] = *in.DefaultValue
					}
					if in.Type != nil {
						pairs[ip+"type"] = string(*in.Type)
					}
					if in.Required != nil {
						pairs[ip+"required"] = strconv.FormatBool(*in.Required)
					}
					if in.Options != nil {
						for k, v := range *in.Options {
							pairs[ip+"options."+k] = v
						}
					}
				}
			}
			for key, v := range pairs {
				if err := build05AccCheckAttr(s, tfNode, prefix+key, v); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
