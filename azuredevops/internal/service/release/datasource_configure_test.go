//go:build all || release

package release

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// TestReleaseDataSources_Configure checks that every release data source
// accepts the pre-configure call and the aggregated client and reports any
// other provider data.
func TestReleaseDataSources_Configure(t *testing.T) {
	constructors := map[string]func() datasource.DataSource{
		"ReleaseAgentArtifacts":                 NewReleaseAgentArtifactsDataSource,
		"ReleaseApprovalHistory":                NewReleaseApprovalHistoryDataSource,
		"ReleaseApprovals":                      NewReleaseApprovalsDataSource,
		"ReleaseArtifactTypes":                  NewReleaseArtifactTypesDataSource,
		"ReleaseChanges":                        NewReleaseChangesDataSource,
		"Release":                               NewReleaseDataSource,
		"ReleaseDefinitionEnvironmentTemplates": NewReleaseDefinitionEnvironmentTemplatesDataSource,
		"ReleaseDefinitionEnvironments":         NewReleaseDefinitionEnvironmentsDataSource,
		"ReleaseDefinitionHistory":              NewReleaseDefinitionHistoryDataSource,
		"ReleaseFolders":                        NewReleaseFoldersDataSource,
		"ReleaseHistory":                        NewReleaseHistoryDataSource,
		"ReleaseIssues":                         NewReleaseIssuesDataSource,
		"ReleaseManualIntervention":             NewReleaseManualInterventionDataSource,
		"ReleaseManualInterventions":            NewReleaseManualInterventionsDataSource,
		"ReleaseTags":                           NewReleaseTagsDataSource,
		"ReleaseTaskAttachments":                NewReleaseTaskAttachmentsDataSource,
	}
	for name, newDataSource := range constructors {
		t.Run(name, func(t *testing.T) {
			ds, ok := newDataSource().(datasource.DataSourceWithConfigure)
			require.True(t, ok, "the data source must implement Configure")
			ctx := context.Background()

			var nilResp datasource.ConfigureResponse
			ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
			require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

			var wrongResp datasource.ConfigureResponse
			ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
			require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")

			var okResp datasource.ConfigureResponse
			ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &okResp)
			require.False(t, okResp.Diagnostics.HasError())
		})
	}
}
