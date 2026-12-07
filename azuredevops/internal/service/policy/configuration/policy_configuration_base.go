package configuration

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// policyConfigurationDataSourceBase holds the provider client the three
// policy configuration data sources share.
type policyConfigurationDataSourceBase struct {
	client *client.AggregatedClient
}

func (b *policyConfigurationDataSourceBase) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	b.client = agg
}

// policyConfigurationPositiveIntegerRegexp matches a decimal integer of at least 1.
func policyConfigurationPositiveIntegerRegexp() *regexp.Regexp {
	return regexp.MustCompile(`^[1-9][0-9]*$`)
}
