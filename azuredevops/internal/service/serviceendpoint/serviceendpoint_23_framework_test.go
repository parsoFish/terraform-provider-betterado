//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// se23ResourceCase describes one of the resources that gained ImportState (marketplace publishing, Artifactory) and
// how to give it a client.
type se23ResourceCase struct {
	name        string
	newResource func() resource.Resource
	setClient   func(r resource.Resource, c *client.AggregatedClient)
}

func se23ResourceCases() []se23ResourceCase {
	setClient := func(r resource.Resource, c *client.AggregatedClient) {
		r.(*endpointResource).client = c
	}
	return []se23ResourceCase{
		{name: "visualstudiomarketplace", newResource: NewServiceEndpointVisualStudioMarketplaceResource, setClient: setClient},
		{name: "artifactory", newResource: NewServiceEndpointArtifactoryResource, setClient: setClient},
	}
}

// TestServiceEndpoint23_ImportLeavesAuthenticationBlocksEmpty: marketplace and
// Artifactory carry their credentials in blocks, which the API never returns; an
// imported resource starts with empty blocks, not unknown or error values.
func TestServiceEndpoint23_ImportLeavesAuthenticationBlocksEmpty(t *testing.T) {
	for _, tc := range se23ResourceCases() {
		t.Run(tc.name, func(t *testing.T) {
			_, _, agg := newImportMocks(t)
			r := tc.newResource()
			tc.setClient(r, agg)
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
			for _, block := range []string{"authentication_token", "authentication_basic"} {
				var got types.List
				require.False(t, imp.State.GetAttribute(context.Background(), path.Root(block), &got).HasError(), block)
				assert.False(t, got.IsNull(), block)
				assert.False(t, got.IsUnknown(), block)
				assert.Empty(t, got.Elements(), block)
			}
		})
	}
}
