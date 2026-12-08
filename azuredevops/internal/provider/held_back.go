package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/audit"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/collection"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/commerce"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/oauthwhitelist"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/organizationpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/orgsettingsreads"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/tenantpolicy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/tokenrevocation"
)

// heldBackResources lists resource types that are not served by the provider
// in 3.0.0: none of them has ever run against a live organisation. Their code,
// unit tests, acceptance tests and examples stay in the repository. To
// re-admit a type, move its line back into resources() once an acceptance test
// has run.
func heldBackResources() []func() resource.Resource {
	return []func() resource.Resource{
		organizationpolicy.NewOrganizationPolicyResource,
		tenantpolicy.NewTenantPolicyResource,
		delegatedauthorization.NewOAuthHostAuthorizationResource,
		delegatedauthorization.NewOAuthAppRegistrationResource,
		audit.NewAuditStreamResource,
		licensing.NewExtensionAssignmentResource,
		tokenrevocation.NewTokenRevocationRuleResource,
		oauthwhitelist.NewOAuthWhitelistEntryResource,
		collection.NewCollectionResource,
	}
}

// heldBackDataSources is the data source counterpart of heldBackResources;
// move a line back into dataSources() to re-admit it.
func heldBackDataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		orgsettingsreads.NewEntraAppInfoDataSource,
		orgsettingsreads.NewTenantPolicyInformationDataSource,
		commerce.NewCommerceOfferSubscriptionDataSource,
	}
}

// Nothing serves the held-back lists. Referencing them keeps the constructors
// compiled and the unused linter quiet.
var (
	_ = heldBackResources
	_ = heldBackDataSources
)
