package approvalsandchecks

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

// approvalTargetResourceTypes are the resource types an approval can be placed on.
var approvalTargetResourceTypes = []string{"endpoint", "environment", "queue", "repository", "securefile", "variablegroup"}

var (
	approvalUUIDPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	approvalNotBlankPattern = regexp.MustCompile(`\S`)
)

func approvalUUIDValidator() validator.String {
	return stringvalidator.RegexMatches(approvalUUIDPattern, "must be a valid UUID")
}

func approvalNotBlankValidator() validator.String {
	return stringvalidator.RegexMatches(approvalNotBlankPattern, "must not be blank")
}

// approvalConvergeConfig bounds the poll that runs when a write's own response is
// not enough to build state from.
type approvalConvergeConfig struct {
	timeout  time.Duration
	interval time.Duration
}

var approvalConverge = approvalConvergeConfig{timeout: 30 * time.Second, interval: time.Second}

// settleAfterWrite returns the check configuration state is built from after a
// create or update. The service is eventually consistent, so a read issued
// straight after the write may still answer with the old object: the write's own
// response is used when it carries the whole object, and only otherwise is the
// read polled until it reflects the write (a version past priorVersion on an
// update, any answer on a create).
func (r *ApprovalResource) settleAfterWrite(ctx context.Context, projectID string, written *pipelineschecksextras.CheckConfiguration, priorVersion *int) (*pipelineschecksextras.CheckConfiguration, error) {
	if approvalResponseIsComplete(written) {
		return written, nil
	}
	if written == nil || written.Id == nil {
		return nil, fmt.Errorf("the service returned no check configuration")
	}
	id := *written.Id
	deadline := time.Now().Add(approvalConverge.timeout)
	var last string
	for {
		check, notFound, err := readCheckFromAPI(r.client, projectID, id)
		switch {
		case err != nil:
			return nil, err
		case notFound:
			last = "the check is not served yet"
		case approvalResponseIsComplete(check) && (priorVersion == nil || *check.Version > *priorVersion):
			return check, nil
		default:
			last = "the check still shows its previous version"
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("check %d did not reflect the write within %s: %s", id, approvalConverge.timeout, last)
		}
		timer := time.NewTimer(approvalConverge.interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// approvalResponseIsComplete reports whether a check configuration carries every
// field state is built from.
func approvalResponseIsComplete(check *pipelineschecksextras.CheckConfiguration) bool {
	return check != nil && check.Id != nil && check.Settings != nil && check.Version != nil &&
		check.Timeout != nil && check.Resource != nil
}

// approvalEmptyStringListDefault defaults a list of strings to the empty list.
type approvalEmptyStringListDefault struct{}

func (approvalEmptyStringListDefault) Description(_ context.Context) string {
	return "defaults to an empty list"
}

func (approvalEmptyStringListDefault) MarkdownDescription(_ context.Context) string {
	return "defaults to an empty list"
}

func (approvalEmptyStringListDefault) DefaultList(_ context.Context, _ defaults.ListRequest, resp *defaults.ListResponse) {
	resp.PlanValue = types.ListValueMust(types.StringType, []attr.Value{})
}
