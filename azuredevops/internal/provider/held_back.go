package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/delegatedauthorization"
)

// heldBackResources lists resource types that are not served by the provider
// in 3.0.0: none of them has ever run against a live organisation. Their code,
// unit tests, acceptance tests and examples stay in the repository until each
// has run live and is served, or is removed. To re-admit a type, move its line
// back into resources() once an acceptance test has run.
func heldBackResources() []func() resource.Resource {
	return []func() resource.Resource{
		delegatedauthorization.NewOAuthHostAuthorizationResource,
		audit.NewAuditStreamResource,
	}
}

// heldBackDataSources is the data source counterpart of heldBackResources. No
// data source is held back; scripts/examples-check.sh reads this function.
func heldBackDataSources() []func() datasource.DataSource {
	return nil
}

// Nothing serves the held-back lists. Referencing them keeps the constructors
// compiled and the unused linter quiet.
var (
	_ = heldBackResources
	_ = heldBackDataSources
)
