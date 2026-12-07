package testutils

// The release side of the wrapper: Delete returns a leased project to the standing range
// by rename; nothing is deleted. See project_pool.go.

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// poolRealCreated holds the ids of projects the real Create made because the pool could
// not serve their configuration (poolFallThrough): they never were standing projects,
// so Delete deletes them for real.
var poolRealCreated = struct {
	sync.Mutex
	ids map[string]struct{}
}{ids: map[string]struct{}{}}

func poolMarkRealCreated(id string) {
	if id == "" {
		return
	}
	poolRealCreated.Lock()
	defer poolRealCreated.Unlock()
	poolRealCreated.ids[id] = struct{}{}
}

func poolIsRealCreated(id string) bool {
	poolRealCreated.Lock()
	defer poolRealCreated.Unlock()
	_, ok := poolRealCreated.ids[id]
	return ok
}

// poolFileLockFor returns the file lock of the client's organisation.
func (r *poolProjectResource) poolFileLockFor() (*poolFileLock, error) {
	if r.lock != nil {
		return r.lock, nil
	}
	if r.client == nil {
		return nil, errors.New("project pool: the provider was not configured: no organisation for the standing-range lock")
	}
	dir, err := poolLockDir()
	if err != nil {
		return nil, err
	}
	return newPoolFileLock(dir, r.client.OrganizationURL)
}

// Delete returns the project to the standing range: it renames it back to a free
// standing name and leaves it live. A project the real Create made for a configuration
// the pool cannot serve is deleted by the real Delete, as before. A project with a name
// that is neither a fixture's nor a standing one is left as it is, with a warning.
func (r *poolProjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var diags diag.Diagnostics
	attr := func(name string) string {
		var value types.String
		diags.Append(req.State.GetAttribute(ctx, path.Root(name), &value)...)
		return value.ValueString()
	}
	id, versionControl, template := attr("id"), attr("version_control"), attr("work_item_template")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("the project id %q in the state is not a UUID: %v", id, err))
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("project pool", "the provider was not configured: no API client to release a project with")
		return
	}
	api := r.newAPI(r.client)
	if poolIsRealCreated(id) || poolUnservableReason(versionControl, template) != "" {
		r.poolDeleteReal(ctx, api, projectID, req, resp)
		return
	}
	lock, err := r.poolFileLockFor()
	if err != nil {
		resp.Diagnostics.AddError("project pool", err.Error())
		return
	}
	if _, err := poolReleaseStanding(ctx, api, lock, projectID, r.opts); err != nil {
		if errors.Is(err, errPoolForeignName) {
			resp.Diagnostics.AddWarning("project pool left the project as it is", err.Error())
			return
		}
		resp.Diagnostics.AddError("project pool", err.Error())
	}
}

// poolDeleteReal runs the real Delete for a project the real Create made, but only while
// the project still carries a fixture or a standing name: the wrapper never deletes a
// project named anything else (it is left, with a warning), and one that is already gone
// needs no delete.
func (r *poolProjectResource) poolDeleteReal(ctx context.Context, api poolAPI, id uuid.UUID, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	info, err := api.Get(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("reading project %s before its delete: %v", id, err))
		return
	}
	if info == nil {
		return
	}
	if !isPoolManagedName(info.Name) {
		resp.Diagnostics.AddWarning("project pool left the project as it is",
			fmt.Sprintf("project %s: %v (the wrapper deletes nothing it does not recognise by name)", id, errPoolForeignName))
		return
	}
	r.deleteReal(ctx, req, resp)
}
