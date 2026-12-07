//go:build all || resource_pipeline_permissions

package build

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pipelinepermissions"
	"github.com/stretchr/testify/require"
)

// pipelinePermissionsFakeAPI is an in-memory permissions service whose reads can lag behind
// its writes.
type pipelinePermissionsFakeAPI struct {
	all     bool
	granted map[int]bool
	// lag is how many reads after a write still answer with the state before it.
	lag      int
	previous *pipelinepermissions.ResourcePipelinePermissions
	// writeResponseStale makes the write answer with the state before it.
	writeResponseStale bool
	missing            bool
	getErr             error
	updateErr          error
	gets               int
	updates            []pipelinepermissions.UpdatePipelinePermisionsForResourceArgs
}

func pipelinePermissionsFakeNotFound() error {
	code := http.StatusNotFound
	return azuredevops.WrappedError{StatusCode: &code}
}

func (f *pipelinePermissionsFakeAPI) object() *pipelinepermissions.ResourcePipelinePermissions {
	all := f.all
	out := &pipelinepermissions.ResourcePipelinePermissions{}
	if f.all {
		out.AllPipelines = &pipelinepermissions.Permission{Authorized: &all}
	}
	list := []pipelinepermissions.PipelinePermission{}
	var ids []int
	for id := range f.granted {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		id := id
		yes := true
		list = append(list, pipelinepermissions.PipelinePermission{Id: &id, Authorized: &yes})
	}
	out.Pipelines = &list
	return out
}

func (f *pipelinePermissionsFakeAPI) GetPipelinePermissionsForResource(context.Context, pipelinepermissions.GetPipelinePermissionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.missing {
		return nil, pipelinePermissionsFakeNotFound()
	}
	if f.lag > 0 && f.previous != nil {
		f.lag--
		return f.previous, nil
	}
	return f.object(), nil
}

func (f *pipelinePermissionsFakeAPI) UpdatePipelinePermisionsForResource(_ context.Context, a pipelinepermissions.UpdatePipelinePermisionsForResourceArgs) (*pipelinepermissions.ResourcePipelinePermissions, error) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	f.updates = append(f.updates, a)
	f.previous = f.object()
	body := a.ResourceAuthorization
	if body.AllPipelines != nil && body.AllPipelines.Authorized != nil {
		f.all = *body.AllPipelines.Authorized
	}
	if f.granted == nil {
		f.granted = map[int]bool{}
	}
	if body.Pipelines != nil {
		for _, p := range *body.Pipelines {
			if *p.Authorized {
				f.granted[*p.Id] = true
			} else {
				delete(f.granted, *p.Id)
			}
		}
	}
	if f.writeResponseStale {
		return f.previous, nil
	}
	return f.object(), nil
}

var (
	pipelinePermissionsTestTarget = pipelinePermissionsTarget{ProjectID: "proj", ResourceType: "endpoint", ResourceID: "res-1"}
	pipelinePermissionsFastPoll   = pipelinePermissionsPoller{timeout: 200 * time.Millisecond, interval: time.Millisecond}
)

func TestPipelinePermissionsAPIResourceID(t *testing.T) {
	require.Equal(t, "res-1", pipelinePermissionsTestTarget.apiResourceID())
	repo := pipelinePermissionsTarget{ProjectID: "proj", ResourceType: "repository", ResourceID: "repo-1"}
	require.Equal(t, "proj.repo-1", repo.apiResourceID(), "a repository is addressed as <project>.<repo>")
	require.Equal(t, "proj/repository/repo-1", pipelinePermissionsID(repo))
}

func TestPipelinePermissionsFromAPICountsOnlyAuthorisedEntries(t *testing.T) {
	yes, no := true, false
	one, two, three := 1, 2, 3
	got := pipelinePermissionsFromAPI(&pipelinepermissions.ResourcePipelinePermissions{
		AllPipelines: &pipelinepermissions.Permission{Authorized: &no},
		Pipelines: &[]pipelinepermissions.PipelinePermission{
			{Id: &three, Authorized: &yes}, {Id: &one, Authorized: &yes}, {Id: &two, Authorized: &no}, {Id: &one, Authorized: &yes}, {Id: nil, Authorized: &yes},
		},
	})
	require.False(t, got.AllPipelines)
	require.Equal(t, []int{1, 3}, got.PipelineIDs, "sorted, de-duplicated, authorised only")
	require.Equal(t, pipelinePermissionsSet{}, pipelinePermissionsFromAPI(nil))
}

func TestPipelinePermissionsPatchAuthorisesWantedAndRevokesTheRest(t *testing.T) {
	patch := pipelinePermissionsPatch(
		pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 2}},
		pipelinePermissionsSet{AllPipelines: false, PipelineIDs: []int{2, 3}},
	)
	require.False(t, *patch.AllPipelines.Authorized)
	got := map[int]bool{}
	for _, p := range *patch.Pipelines {
		got[*p.Id] = *p.Authorized
	}
	require.Equal(t, map[int]bool{1: false, 2: true, 3: true}, got)
}

func TestPipelinePermissionsApplySetsExactlyTheWantedSet(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{all: true, granted: map[int]bool{1: true, 9: true}}
	got, err := pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget,
		pipelinePermissionsSet{PipelineIDs: []int{2, 9}}, pipelinePermissionsFastPoll)
	require.NoError(t, err)
	require.Equal(t, pipelinePermissionsSet{PipelineIDs: []int{2, 9}}, got)
	require.Len(t, api.updates, 1)
	require.Equal(t, "res-1", *api.updates[0].ResourceId)
	require.Equal(t, "endpoint", *api.updates[0].ResourceType)
	require.Equal(t, 1, api.gets, "the write's own response confirms the set; only the pre-write read happened")
}

// The service can lag after a write: when the write's response does not show the wanted set,
// the read is polled until it does, and stale answers in between are never taken as state.
func TestPipelinePermissionsApplyPollsThroughStaleReads(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{1: true}, writeResponseStale: true, lag: 2}
	got, err := pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget,
		pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{4}}, pipelinePermissionsFastPoll)
	require.NoError(t, err)
	require.Equal(t, pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{4}}, got)
	require.GreaterOrEqual(t, api.gets, 4, "two stale reads were skipped")
}

func TestPipelinePermissionsApplyTimesOutWithAClearError(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{writeResponseStale: true, lag: 1 << 20}
	api.previous = &pipelinepermissions.ResourcePipelinePermissions{}
	_, err := pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget,
		pipelinePermissionsSet{PipelineIDs: []int{4}}, pipelinePermissionsFastPoll)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timed out")
	require.Contains(t, err.Error(), "pipeline_ids=[4]")
}

func TestPipelinePermissionsApplyStopsWhenTheContextEnds(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{writeResponseStale: true, lag: 1 << 20}
	api.previous = &pipelinepermissions.ResourcePipelinePermissions{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := pipelinePermissionsApply(ctx, api, pipelinePermissionsTestTarget, pipelinePermissionsSet{PipelineIDs: []int{4}},
		pipelinePermissionsPoller{timeout: time.Minute, interval: time.Hour})
	require.ErrorIs(t, err, context.Canceled)
}

func TestPipelinePermissionsApplySurfacesServiceErrors(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{updateErr: errors.New("forbidden")}
	_, err := pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget, pipelinePermissionsSet{}, pipelinePermissionsFastPoll)
	require.ErrorContains(t, err, "forbidden")

	api = &pipelinePermissionsFakeAPI{getErr: errors.New("unavailable")}
	_, err = pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget, pipelinePermissionsSet{}, pipelinePermissionsFastPoll)
	require.ErrorContains(t, err, "unavailable")
	require.Empty(t, api.updates, "nothing is written when the current state cannot be read")
}

func TestPipelinePermissionsApplyToAResourceTheServiceDoesNotKnowYet(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{missing: true, writeResponseStale: true}
	api.previous = &pipelinepermissions.ResourcePipelinePermissions{}
	// The pre-write read says not-found; the write still goes out against an empty current set.
	_, err := pipelinePermissionsApply(context.Background(), api, pipelinePermissionsTestTarget,
		pipelinePermissionsSet{PipelineIDs: []int{3}}, pipelinePermissionsFastPoll)
	require.Len(t, api.updates, 1)
	require.Error(t, err, "the read after the write still reports not found, which is a timeout, never success")
}

func TestPipelinePermissionsReadReportsNotFoundAndFailures(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{missing: true}
	_, notFound, err := pipelinePermissionsRead(context.Background(), api, pipelinePermissionsTestTarget)
	require.NoError(t, err)
	require.True(t, notFound)

	api = &pipelinePermissionsFakeAPI{getErr: errors.New("unavailable")}
	_, notFound, err = pipelinePermissionsRead(context.Background(), api, pipelinePermissionsTestTarget)
	require.Error(t, err)
	require.False(t, notFound, "a failure other than not-found is never treated as gone")
}

func TestPipelinePermissionsRevokeWithdrawsOnlyWhatIsHeld(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{all: true, granted: map[int]bool{1: true, 2: true, 7: true}}
	err := pipelinePermissionsRevoke(context.Background(), api, pipelinePermissionsTestTarget,
		pipelinePermissionsSet{AllPipelines: false, PipelineIDs: []int{1, 2}})
	require.NoError(t, err)
	require.True(t, api.all, "the all-pipelines flag was not held, so it stays")
	require.Equal(t, map[int]bool{7: true}, api.granted, "a pipeline authorised outside Terraform stays")

	err = pipelinePermissionsRevoke(context.Background(), api, pipelinePermissionsTestTarget, pipelinePermissionsSet{AllPipelines: true})
	require.NoError(t, err)
	require.False(t, api.all)
	require.Equal(t, map[int]bool{7: true}, api.granted)
}

func TestPipelinePermissionsRevokeSendsNothingWhenNothingHeldRemains(t *testing.T) {
	api := &pipelinePermissionsFakeAPI{granted: map[int]bool{7: true}}
	require.NoError(t, pipelinePermissionsRevoke(context.Background(), api, pipelinePermissionsTestTarget, pipelinePermissionsSet{PipelineIDs: []int{1}}))
	require.Empty(t, api.updates)

	gone := &pipelinePermissionsFakeAPI{missing: true}
	require.NoError(t, pipelinePermissionsRevoke(context.Background(), gone, pipelinePermissionsTestTarget, pipelinePermissionsSet{AllPipelines: true}),
		"a resource that no longer exists has nothing left to revoke")
	require.Empty(t, gone.updates)
}

func TestPipelinePermissionsSetEquality(t *testing.T) {
	a := pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{3, 1}}
	require.True(t, a.equal(pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 3}}))
	require.False(t, a.equal(pipelinePermissionsSet{AllPipelines: false, PipelineIDs: []int{1, 3}}))
	require.False(t, a.equal(pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1}}))
	require.False(t, a.equal(pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{1, 4}}))
}

func TestPipelinePermissionsModelConversionRoundTrips(t *testing.T) {
	ctx := context.Background()
	allPipelines, ids := pipelinePermissionsToModelSet(pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{9, 4}})
	model := pipelinePermissionsModel{AllPipelines: allPipelines, PipelineIDs: ids}
	got, diags := pipelinePermissionsFromModel(ctx, &model)
	require.False(t, diags.HasError())
	require.Equal(t, pipelinePermissionsSet{AllPipelines: true, PipelineIDs: []int{4, 9}}, got)

	_, empty := pipelinePermissionsToModelSet(pipelinePermissionsSet{})
	require.False(t, empty.IsNull(), "no pipelines is an empty set, never null")
	require.Empty(t, empty.Elements())
}

func TestPipelinePermissionsSchemasAreValid(t *testing.T) {
	ctx := context.Background()
	var rs resource.SchemaResponse
	NewPipelinePermissionsResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	require.False(t, rs.Diagnostics.HasError(), "%s", rs.Diagnostics)
	require.Empty(t, rs.Schema.ValidateImplementation(ctx))
	for _, name := range []string{"id", "project_id", "resource_type", "resource_id", "all_pipelines", "pipeline_ids"} {
		require.Contains(t, rs.Schema.Attributes, name)
	}

	var ds datasource.SchemaResponse
	NewPipelinePermissionsDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError(), "%s", ds.Diagnostics)
	require.Empty(t, ds.Schema.ValidateImplementation(ctx))
	require.True(t, ds.Schema.Attributes["resource_id"].IsRequired())
	require.True(t, ds.Schema.Attributes["pipeline_ids"].IsComputed())

	var meta resource.MetadataResponse
	NewPipelinePermissionsResource().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	require.Equal(t, "betterado_pipeline_permissions", meta.TypeName)
}

func TestPipelinePermissionsImportRejectsMalformedIDs(t *testing.T) {
	r := &PipelinePermissionsResource{}
	for _, bad := range []string{"", "proj", "proj/endpoint", "proj//res", "/endpoint/res"} {
		var resp resource.ImportStateResponse
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &resp)
		require.True(t, resp.Diagnostics.HasError(), "id %q must be rejected", bad)
	}
}
