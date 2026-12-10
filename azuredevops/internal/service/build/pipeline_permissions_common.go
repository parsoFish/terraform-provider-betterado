package build

// pipeline_permissions_common.go — the read, apply and revoke logic behind
// betterado_pipeline_permissions and its data source: the authoritative set of pipelines
// authorised to use one resource (all pipelines, or a list of pipeline ids).
//
// Every helper is prefixed pipelinePermissions so it cannot collide with a helper of another
// resource in this package.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	pipelinePermissionsRepositoryType = "repository"
)

// pipelinePermissionsResourceTypes are the resource types the service holds pipeline
// permissions for.
var pipelinePermissionsResourceTypes = []string{"endpoint", "queue", "variablegroup", "environment", "repository", "securefile"}

// pipelinePermissionsAPI is the part of the pipeline permissions client these helpers use.
type pipelinePermissionsAPI interface {
	GetPipelinePermissionsForResource(context.Context, pipelinepermissions.GetPipelinePermissionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error)
	UpdatePipelinePermisionsForResource(context.Context, pipelinepermissions.UpdatePipelinePermisionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error)
}

// pipelinePermissionsTarget names the resource whose permissions are managed.
type pipelinePermissionsTarget struct {
	ProjectID    string
	ResourceType string
	ResourceID   string
}

// apiResourceID is the id the service uses: a repository is addressed as "<project>.<repo>".
func (t pipelinePermissionsTarget) apiResourceID() string {
	if strings.EqualFold(t.ResourceType, pipelinePermissionsRepositoryType) {
		return t.ProjectID + "." + t.ResourceID
	}
	return t.ResourceID
}

// pipelinePermissionsSet is the authorisation held on a resource.
type pipelinePermissionsSet struct {
	AllPipelines bool
	PipelineIDs  []int
}

func (s pipelinePermissionsSet) equal(o pipelinePermissionsSet) bool {
	if s.AllPipelines != o.AllPipelines || len(s.PipelineIDs) != len(o.PipelineIDs) {
		return false
	}
	a, b := pipelinePermissionsSorted(s.PipelineIDs), pipelinePermissionsSorted(o.PipelineIDs)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func pipelinePermissionsSorted(ids []int) []int {
	out := append([]int(nil), ids...)
	sort.Ints(out)
	return out
}

// pipelinePermissionsFromAPI reduces the service's object to the authorised set. An entry
// counts only when its authorized flag is true.
func pipelinePermissionsFromAPI(p *pipelinepermissions.ResourcePipelinePermissions) pipelinePermissionsSet {
	var out pipelinePermissionsSet
	if p == nil {
		return out
	}
	if p.AllPipelines != nil && p.AllPipelines.Authorized != nil {
		out.AllPipelines = *p.AllPipelines.Authorized
	}
	seen := map[int]bool{}
	if p.Pipelines != nil {
		for _, pipe := range *p.Pipelines {
			if pipe.Id == nil || pipe.Authorized == nil || !*pipe.Authorized || seen[*pipe.Id] {
				continue
			}
			seen[*pipe.Id] = true
			out.PipelineIDs = append(out.PipelineIDs, *pipe.Id)
		}
	}
	sort.Ints(out.PipelineIDs)
	return out
}

// pipelinePermissionsRead returns the authorised set of a resource. notFound is true when the
// service reports the resource does not exist.
func pipelinePermissionsRead(ctx context.Context, api pipelinePermissionsAPI, t pipelinePermissionsTarget) (pipelinePermissionsSet, bool, error) {
	project, resourceType, resourceID := t.ProjectID, t.ResourceType, t.apiResourceID()
	got, err := api.GetPipelinePermissionsForResource(ctx, pipelinepermissions.GetPipelinePermissionsForResourceArgs{
		Project: &project, ResourceType: &resourceType, ResourceId: &resourceID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return pipelinePermissionsSet{}, true, nil
		}
		return pipelinePermissionsSet{}, false, err
	}
	return pipelinePermissionsFromAPI(got), false, nil
}

// pipelinePermissionsPatch builds the update that moves the resource from current to want:
// every wanted pipeline is authorised, every pipeline authorised now and not wanted is
// revoked, and the all-pipelines flag is set to the wanted value.
func pipelinePermissionsPatch(current, want pipelinePermissionsSet) *pipelinepermissions.ResourcePipelinePermissions {
	wanted := map[int]bool{}
	var entries []pipelinepermissions.PipelinePermission
	for _, id := range pipelinePermissionsSorted(want.PipelineIDs) {
		id := id
		wanted[id] = true
		authorized := true
		entries = append(entries, pipelinepermissions.PipelinePermission{Id: &id, Authorized: &authorized})
	}
	for _, id := range pipelinePermissionsSorted(current.PipelineIDs) {
		id := id
		if wanted[id] {
			continue
		}
		authorized := false
		entries = append(entries, pipelinepermissions.PipelinePermission{Id: &id, Authorized: &authorized})
	}
	all := want.AllPipelines
	return &pipelinepermissions.ResourcePipelinePermissions{
		AllPipelines: &pipelinepermissions.Permission{Authorized: &all},
		Pipelines:    &entries,
	}
}

// pipelinePermissionsPoller bounds the wait for the service to report a write.
type pipelinePermissionsPoller struct {
	timeout  time.Duration
	interval time.Duration
}

func pipelinePermissionsDefaultPoller() pipelinePermissionsPoller {
	return pipelinePermissionsPoller{} // the retry package's defaults
}

// pipelinePermissionsApply makes the resource hold exactly want and returns the set the
// service reports. The service is eventually consistent after a write: when the write's own
// response does not already show want, the read is polled (bounded, context-aware) until it
// does, and a timeout is an error that names both sets.
func pipelinePermissionsApply(ctx context.Context, api pipelinePermissionsAPI, t pipelinePermissionsTarget, want pipelinePermissionsSet, poll pipelinePermissionsPoller) (pipelinePermissionsSet, error) {
	current, notFound, err := pipelinePermissionsRead(ctx, api, t)
	if err != nil {
		return pipelinePermissionsSet{}, fmt.Errorf("reading current pipeline permissions: %w", err)
	}
	if notFound {
		current = pipelinePermissionsSet{}
	}
	project, resourceType, resourceID := t.ProjectID, t.ResourceType, t.apiResourceID()
	written, err := api.UpdatePipelinePermisionsForResource(ctx, pipelinepermissions.UpdatePipelinePermisionsForResourceArgs{
		Project: &project, ResourceType: &resourceType, ResourceId: &resourceID,
		ResourceAuthorization: pipelinePermissionsPatch(current, want),
	})
	if err != nil {
		return pipelinePermissionsSet{}, fmt.Errorf("updating pipeline permissions: %w", err)
	}
	if got := pipelinePermissionsFromAPI(written); written != nil && got.equal(want) {
		return got, nil
	}
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the service to report all_pipelines=%v pipeline_ids=%v", want.AllPipelines, pipelinePermissionsSorted(want.PipelineIDs)),
		Timeout:  retry.Or(poll.timeout, pipelinePermissionsSettleTimeout),
		Interval: poll.interval,
	}, func(ctx context.Context) (pipelinePermissionsSet, bool, error) {
		got, notFound, err := pipelinePermissionsRead(ctx, api, t)
		if err != nil {
			return pipelinePermissionsSet{}, false, fmt.Errorf("reading pipeline permissions after the update: %w", err)
		}
		return got, !notFound && got.equal(want), nil
	})
	if err != nil {
		return pipelinePermissionsSet{}, retry.Describe(err, func(timeout *retry.TimeoutError) string {
			return fmt.Sprintf("timed out after %s waiting for the service to report all_pipelines=%v pipeline_ids=%v; it reports all_pipelines=%v pipeline_ids=%v",
				timeout.Timeout, want.AllPipelines, pipelinePermissionsSorted(want.PipelineIDs), got.AllPipelines, got.PipelineIDs)
		})
	}
	return got, nil
}

// pipelinePermissionsRevoke withdraws exactly what held names: the all-pipelines flag when it
// is set and each listed pipeline. It reads first and sends nothing when none of it is
// still authorised, and treats a resource that no longer exists as already revoked.
func pipelinePermissionsRevoke(ctx context.Context, api pipelinePermissionsAPI, t pipelinePermissionsTarget, held pipelinePermissionsSet) error {
	current, notFound, err := pipelinePermissionsRead(ctx, api, t)
	if err != nil {
		return fmt.Errorf("reading current pipeline permissions: %w", err)
	}
	if notFound {
		return nil
	}
	heldIDs := map[int]bool{}
	for _, id := range held.PipelineIDs {
		heldIDs[id] = true
	}
	remaining := pipelinePermissionsSet{AllPipelines: current.AllPipelines && !held.AllPipelines}
	revoke := false
	if current.AllPipelines && held.AllPipelines {
		revoke = true
	}
	for _, id := range current.PipelineIDs {
		if heldIDs[id] {
			revoke = true
			continue
		}
		remaining.PipelineIDs = append(remaining.PipelineIDs, id)
	}
	if !revoke {
		return nil
	}
	_, err = pipelinePermissionsApply(ctx, api, t, remaining, pipelinePermissionsDefaultPoller())
	return err
}

// pipelinePermissionsSettleTimeout bounds how long a write waits for the service to
// report the permissions it has just accepted.
const pipelinePermissionsSettleTimeout = 90 * time.Second
