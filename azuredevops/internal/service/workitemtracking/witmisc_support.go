package workitemtracking

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Support shared by the work item tag, template, classification node, artifact
// link type and Boards GitHub connection resources and data sources. Every name
// carries the witMisc prefix: other work packages add files to this package.

// witMiscUUIDRegexp matches a canonical GUID.
var witMiscUUIDRegexp = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// witMiscNonBlankRegexp matches a string holding at least one non-whitespace character.
var witMiscNonBlankRegexp = regexp.MustCompile(`\S`)

// witMiscBlankMessage is the validator message for an empty or blank string.
const witMiscBlankMessage = "value must not be empty or whitespace"

// Bounds of the wait for the service to show a write. Variables so a unit test
// can shorten them.
var (
	witMiscPollTimeout  time.Duration // zero: the retry package's default
	witMiscPollInterval time.Duration // zero: the retry package's default
)

// witMiscClientFromProviderData converts the provider data handed to Configure.
// A nil value means the provider is not configured yet and yields a nil client.
func witMiscClientFromProviderData(providerData any) (*client.AggregatedClient, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", providerData),
		)
		return nil, diags
	}
	return c, diags
}

// witMiscPoll calls check until it reports done, returns an error, or the
// timeout or the context ends. check returns (done, err): a non-nil err stops
// the wait at once. On timeout the error names what was awaited.
func witMiscPoll(ctx context.Context, timeout, interval time.Duration, awaited string, check func() (bool, error)) error {
	return retry.Until(ctx, retry.Options{What: awaited, Timeout: timeout, Interval: interval}, func(context.Context) (bool, error) {
		return check()
	})
}
