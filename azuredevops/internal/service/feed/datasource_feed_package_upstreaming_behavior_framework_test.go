//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feedUpstreamingDataSourceTest(fake *feedUpstreamingFake) *feedPackageUpstreamingBehaviorDataSource {
	return &feedPackageUpstreamingBehaviorDataSource{client: &client.AggregatedClient{PackageUpstreamingClient: fake, Ctx: context.Background()}}
}

func feedUpstreamingDataSourceConfig(protocol, pkg string) feedPackageUpstreamingBehaviorModel {
	return feedPackageUpstreamingBehaviorModel{
		ID:                            types.StringNull(),
		FeedID:                        types.StringValue(feedViewTestFeedID.String()),
		ProjectID:                     types.StringNull(),
		Protocol:                      types.StringValue(protocol),
		PackageName:                   types.StringValue(pkg),
		VersionsFromExternalUpstreams: types.StringNull(),
	}
}

func TestFeedPackageUpstreamingBehaviorDataSource_Read(t *testing.T) {
	fake := &feedUpstreamingFake{reads: []string{"allowExternalVersions"}}
	resp := feedWP05ReadDataSource(t, feedUpstreamingDataSourceTest(fake), feedUpstreamingDataSourceConfig("cargo", "serde"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got feedPackageUpstreamingBehaviorModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "allowExternalVersions", got.VersionsFromExternalUpstreams.ValueString())
	assert.Equal(t, feedViewTestFeedID.String()+"/cargo/serde", got.ID.ValueString())
	assert.Empty(t, fake.gotArgs[0].Project)
}

func TestFeedPackageUpstreamingBehaviorDataSource_Read_Errors(t *testing.T) {
	fake := &feedUpstreamingFake{getErr: errors.New("boom")}
	resp := feedWP05ReadDataSource(t, feedUpstreamingDataSourceTest(fake), feedUpstreamingDataSourceConfig("npm", "x"))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")

	fake = &feedUpstreamingFake{reads: []string{"auto"}}
	resp = feedWP05ReadDataSource(t, feedUpstreamingDataSourceTest(fake), feedUpstreamingDataSourceConfig("maven", "no-colon"))
	require.True(t, resp.Diagnostics.HasError(), "a Maven name without groupId:artifactId is refused before any call")
	assert.Zero(t, fake.getCalls)
}
