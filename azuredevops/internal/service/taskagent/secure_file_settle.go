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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
)

// secureFileSettleTimeout bounds how long a write waits for a read to reflect it: the
// service is eventually consistent, and the responses of an upload or a patch lack the
// modification stamps the read carries.
const secureFileSettleTimeout = 2 * time.Minute

// secureFileSettlePollInterval is a variable so unit tests can poll quickly.
var secureFileSettlePollInterval = 2 * time.Second

// secureFileSettle polls the secure file until a read shows the written name and, when
// wantProps is non-nil, exactly the written properties. It returns that read.
func secureFileSettle(ctx context.Context, c *client.AggregatedClient, projectID string, id uuid.UUID,
	wantName string, wantProps map[string]string,
) (*taskagent.SecureFile, error) {
	deadline := time.Now().Add(secureFileSettleTimeout)
	var last string
	for {
		file, err := c.SecureFilesClient.GetSecureFile(ctx, &securefiles.GetSecureFileArgs{
			Project: &projectID, SecureFileID: &id,
		})
		switch {
		case err != nil && !utils.ResponseWasNotFound(err):
			return nil, err
		case err != nil:
			last = "the file is not visible yet"
		case secureFileMatches(file, wantName, wantProps):
			return file, nil
		default:
			last = "the file still shows the previous name or properties"
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("secure file %s did not settle within %s: %s", id, secureFileSettleTimeout, last)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(secureFileSettlePollInterval):
		}
	}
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
