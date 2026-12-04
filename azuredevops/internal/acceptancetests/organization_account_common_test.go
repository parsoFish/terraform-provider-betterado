//go:build all || resource_organization || data_organization

package acceptancetests

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// organizationAccountDirectGet reads Organizations/Me with the live credentials
// and returns the organization name taken from the provider's URL and the
// response, for read-back assertions and destroy checks.
func organizationAccountDirectGet() (map[string]interface{}, error) {
	c, err := testutils.GetDirectClient()
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimRight(c.OrganizationURL, "/"), "/")
	org, err := c.OrganizationAccountClient.GetOrganizationMe(c.Ctx, parts[len(parts)-1])
	if err != nil {
		return nil, err
	}
	collections := 0
	if org.Collections != nil {
		collections = len(*org.Collections)
	}
	return map[string]interface{}{
		"id":          converter.ToString(org.Id, ""),
		"name":        converter.ToString(org.Name, ""),
		"collections": collections,
	}, nil
}

// organizationAccountCheckSet asserts every computed attribute of the
// organization record is populated, without naming any value.
func organizationAccountCheckSet(tfNode string) resource.TestCheckFunc {
	checks := []resource.TestCheckFunc{}
	for _, attr := range []string{
		"id", "name", "type", "status", "preferred_region", "preferred_geography",
		"date_created", "last_updated", "properties.%",
		"collections.#", "collections.0.id", "collections.0.name", "collections.0.data.%",
	} {
		checks = append(checks, resource.TestCheckResourceAttrSet(tfNode, attr))
	}
	return resource.ComposeTestCheckFunc(checks...)
}

// organizationAccountCaptureEvidence stores the shape of the record read back
// from the API. The values identify a real organization, so the capture holds
// only the names of the fields and whether each was populated.
func organizationAccountCaptureEvidence(label, tfNode string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[tfNode]
		if !ok {
			return fmt.Errorf("%s not found in state", tfNode)
		}
		live, err := organizationAccountDirectGet()
		if err != nil {
			return fmt.Errorf("reading Organizations/Me: %w", err)
		}
		populated := map[string]bool{}
		for _, attr := range []string{"id", "name", "type", "status", "preferred_region", "preferred_geography", "date_created", "last_updated"} {
			populated[attr] = rs.Primary.Attributes[attr] != ""
		}
		_ = testutils.CaptureLiveEvidence(label, "_apis/Organization/Organizations/Me", map[string]interface{}{
			"fields_populated":  populated,
			"collections_count": live["collections"],
		})
		return nil
	}
}
