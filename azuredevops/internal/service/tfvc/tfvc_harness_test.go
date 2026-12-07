//go:build all || tfvc

package tfvc

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

func init() {
	tfvcBranchSettleTimeout = 15 * time.Second
}

// tfvcFake is an in-memory TFVC service. A branch changeset makes the branch
// appear and a delete changeset makes it vanish, both only after staleReads
// reads that still show the state before.
type tfvcFake struct {
	tfvc.Client

	mu         sync.Mutex
	branches   map[string]*git.TfvcBranch
	visible    map[string]bool
	staleReads int
	staleLeft  int
	nextID     int
	checkIns   []git.TfvcChangeset
	checkInErr error
	getErr     error
	listArgs   []tfvc.GetBranchesArgs
	refArgs    []tfvc.GetBranchRefsArgs
	csArgs     []tfvc.GetChangesetArgs
	changesets map[int]*git.TfvcChangeset
}

func newTfvcFake() *tfvcFake {
	return &tfvcFake{branches: map[string]*git.TfvcBranch{}, visible: map[string]bool{}, nextID: 100, changesets: map[int]*git.TfvcChangeset{}}
}

func tfvcStr(s string) *string { return &s }

func tfvcHTTPError(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func (f *tfvcFake) addBranch(p string) {
	owner := "Fabrikam Admin"
	deleted := false
	f.branches[p] = &git.TfvcBranch{Path: tfvcStr(p), Description: tfvcStr("a branch"), IsDeleted: &deleted, Owner: &webapi.IdentityRef{DisplayName: &owner}}
	f.visible[p] = true
}

func (f *tfvcFake) CreateChangeset(_ context.Context, args tfvc.CreateChangesetArgs) (*git.TfvcChangesetRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.checkInErr != nil {
		return nil, f.checkInErr
	}
	f.checkIns = append(f.checkIns, *args.Changeset)
	for _, change := range *args.Changeset.Changes {
		p := change.Item.(map[string]interface{})["path"].(string)
		switch *change.ChangeType {
		case git.VersionControlChangeTypeValues.Branch:
			f.addBranch(p)
			f.visible[p] = f.staleReads == 0
			parent := *change.SourceServerItem
			f.branches[p].Parent = &git.TfvcShallowBranchRef{Path: &parent}
		case git.VersionControlChangeTypeValues.Delete:
			f.visible[p] = f.staleReads > 0
			delete(f.branches, p)
			if f.staleReads > 0 {
				f.addBranch(p)
			}
		}
	}
	f.staleLeft = f.staleReads
	f.nextID++
	id := f.nextID
	return &git.TfvcChangesetRef{ChangesetId: &id}, nil
}

func (f *tfvcFake) GetBranch(_ context.Context, args tfvc.GetBranchArgs) (*git.TfvcBranch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	p := *args.Path
	if f.staleLeft > 0 {
		f.staleLeft--
		if f.staleLeft == 0 {
			// The stale window ends: what was written becomes visible.
			if _, exists := f.branches[p]; exists {
				f.visible[p] = !f.visible[p]
			}
		}
	}
	b, ok := f.branches[p]
	if !ok || !f.visible[p] {
		return nil, tfvcHTTPError(http.StatusNotFound)
	}
	return b, nil
}

func (f *tfvcFake) GetBranches(_ context.Context, args tfvc.GetBranchesArgs) (*[]git.TfvcBranch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listArgs = append(f.listArgs, args)
	if f.getErr != nil {
		return nil, f.getErr
	}
	out := []git.TfvcBranch{}
	for _, b := range f.branches {
		out = append(out, *b)
	}
	return &out, nil
}

func (f *tfvcFake) GetBranchRefs(_ context.Context, args tfvc.GetBranchRefsArgs) (*[]git.TfvcBranchRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refArgs = append(f.refArgs, args)
	if f.getErr != nil {
		return nil, f.getErr
	}
	out := []git.TfvcBranchRef{}
	for _, b := range f.branches {
		out = append(out, git.TfvcBranchRef{Path: b.Path, Description: b.Description, IsDeleted: b.IsDeleted, Owner: b.Owner})
	}
	return &out, nil
}

func (f *tfvcFake) GetChangeset(_ context.Context, args tfvc.GetChangesetArgs) (*git.TfvcChangeset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.csArgs = append(f.csArgs, args)
	if f.getErr != nil {
		return nil, f.getErr
	}
	cs, ok := f.changesets[*args.Id]
	if !ok {
		return nil, tfvcHTTPError(http.StatusNotFound)
	}
	return cs, nil
}

func tfvcAgg(f *tfvcFake) *client.AggregatedClient { return &client.AggregatedClient{TfvcClient: f} }

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}
