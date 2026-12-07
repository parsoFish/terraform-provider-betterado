package git

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var gitListingUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// gitListingUUIDValidators rejects a value that is not a canonical UUID.
func gitListingUUIDValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(gitListingUUIDPattern, "must be a UUID")}
}

// gitListingConfigure extracts the aggregated client from a data source's
// ConfigureRequest. A nil ProviderData (the framework calls Configure before the
// provider is configured) yields a nil client and no diagnostics.
func gitListingConfigure(req datasource.ConfigureRequest) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if req.ProviderData == nil {
		return nil, diags
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return nil, diags
	}
	return c, diags
}

// gitListingNotConfigured is the diagnostic every listing data source reports when
// Read runs before the provider has been configured.
func gitListingNotConfigured(diags *diag.Diagnostics) {
	diags.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
}

// gitListingNotFoundHint turns a 404 from a repository-scoped listing into a message
// that names the repository, since the service answers 404 for an unknown repository.
func gitListingNotFoundHint(what, repositoryID string, err error) string {
	return fmt.Sprintf("%s: repository %q was not found (or the project does not contain it): %v", what, repositoryID, err)
}

// gitListingProject returns the optional project scope of a listing, or nil when unset.
func gitListingProject(projectID string) *string {
	trimmed := strings.TrimSpace(projectID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
