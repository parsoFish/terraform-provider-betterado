//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// feedTestFastSettle shortens the wait that follows a feed write.
func feedTestFastSettle(t *testing.T) {
	t.Helper()
	interval, timeout := feedSettleInterval, feedSettleTimeout
	feedSettleInterval, feedSettleTimeout = time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { feedSettleInterval, feedSettleTimeout = interval, timeout })
}

// feedTestCaughtUpClient is a service whose reads show a write at once: after an UpdateFeed
// the mock expects, GetFeed answers with that update's response.
type feedTestCaughtUpClient struct {
	*azdosdkmocks.MockFeedClient
	updated *feedapi.Feed
}

func (c *feedTestCaughtUpClient) UpdateFeed(ctx context.Context, args feedapi.UpdateFeedArgs) (*feedapi.Feed, error) {
	f, err := c.MockFeedClient.UpdateFeed(ctx, args)
	c.updated = f
	return f, err
}

func (c *feedTestCaughtUpClient) GetFeed(ctx context.Context, args feedapi.GetFeedArgs) (*feedapi.Feed, error) {
	if c.updated != nil {
		return c.updated, nil
	}
	return c.MockFeedClient.GetFeed(ctx, args)
}

// feedTestLaggingUpdate changes the description of a feed whose reads answer as reads says
// (the last one repeats), and returns the state, the warnings and how many reads were made.
func feedTestLaggingUpdate(t *testing.T, reads func(call int) (*feedapi.Feed, error)) (got feedModel, warnings, calls int) {
	t.Helper()
	feedTestFastSettle(t)
	mock := azdosdkmocks.NewMockFeedClient(gomock.NewController(t))
	r := &feedFrameworkResource{client: &client.AggregatedClient{FeedClient: mock}}
	mock.EXPECT().UpdateFeed(gomock.Any(), gomock.Any()).Return(feedTestDescribed("new"), nil)
	mock.EXPECT().GetFeed(gomock.Any(), gomock.Any()).AnyTimes().DoAndReturn(func(context.Context, feedapi.GetFeedArgs) (*feedapi.Feed, error) {
		calls++
		return reads(calls)
	})
	state, plan := feedTestState(), feedTestState()
	state.Description = types.StringValue("old")
	plan.Description = types.StringValue("new")
	resp := feedTestUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return feedTestDecode(t, resp.State), resp.Diagnostics.WarningsCount(), calls
}

func feedTestDescribed(description string) *feedapi.Feed {
	f := feedTestAPIFeed("old-name")
	f.Description = converter.String(description)
	return f
}

// Replicas catch up one at a time: a read that shows the write can be followed by one that
// does not, and an apply that returned in between would be planned again.
func TestFeedResource_Update_WaitsUntilReadsShowTheWrite(t *testing.T) {
	got, warnings, calls := feedTestLaggingUpdate(t, func(call int) (*feedapi.Feed, error) {
		if call == 1 || call == 4 {
			return feedTestDescribed("old"), nil
		}
		return feedTestDescribed("new"), nil
	})
	assert.Equal(t, "new", got.Description.ValueString())
	assert.Zero(t, warnings)
	assert.Equal(t, 4+feedSettleStableReads, calls, "the streak starts again after the stale read")
}

func TestFeedResource_Update_AWaitThatDoesNotFinishWarnsAndKeepsTheWrite(t *testing.T) {
	for name, reads := range map[string]func(int) (*feedapi.Feed, error){
		"the reads stay stale": func(int) (*feedapi.Feed, error) { return feedTestDescribed("old"), nil },
		"the read fails":       func(int) (*feedapi.Feed, error) { return nil, errors.New("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			got, warnings, _ := feedTestLaggingUpdate(t, reads)
			assert.Equal(t, "new", got.Description.ValueString(), "state holds what the service accepted")
			assert.Equal(t, 1, warnings)
		})
	}
}
