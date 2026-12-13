package taskagent

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
)

// secureFileSettleTimeout bounds how long a write waits for a read to reflect it: the
// service is eventually consistent, and the responses of an upload or a patch lack the
// modification stamps the read carries.

// secureFileSettlePollInterval is a variable so unit tests can poll quickly.
var secureFileSettlePollInterval time.Duration // zero: the retry package's default

// secureFileSettle polls the secure file until a read shows the written name and, when
// wantProps is non-nil, exactly the written properties. It returns that read.
func secureFileSettle(ctx context.Context, c *client.AggregatedClient, projectID string, id uuid.UUID,
	wantName string, wantProps map[string]string,
) (*taskagent.SecureFile, error) {
	var last string
	file, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("secure file %s to settle", id),
		Timeout:   secureFileSettleTimeout,
		Interval:  secureFileSettlePollInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*taskagent.SecureFile, bool, error) {
		file, err := c.SecureFilesClient.GetSecureFile(ctx, &securefiles.GetSecureFileArgs{
			Project: &projectID, SecureFileID: &id,
		})
		switch {
		case err != nil:
			last = "the file is not visible yet"
			return nil, false, err
		case secureFileMatches(file, wantName, wantProps):
			return file, true, nil
		}
		last = "the file still shows the previous name or properties"
		return file, false, nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("secure file %s did not settle within %s: %s", id, timeout.Timeout, last)
		})
	}
	return file, nil
}

func secureFileMatches(file *taskagent.SecureFile, wantName string, wantProps map[string]string) bool {
	if file == nil || file.Id == nil || file.Name == nil || *file.Name != wantName {
		return false
	}
	if wantProps == nil {
		return true
	}
	got := map[string]string{}
	if file.Properties != nil {
		got = *file.Properties
	}
	return maps.Equal(got, wantProps)
}

// secureFileSettleTimeout bounds how long a write waits for the file to show.
const secureFileSettleTimeout = 2 * time.Minute
