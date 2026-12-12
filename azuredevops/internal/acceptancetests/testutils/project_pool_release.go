package testutils

// The release side of the wrapper: Delete returns a leased project to the standing range
// by rename; nothing is deleted. See project_pool.go.

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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

// Delete returns a leased project to the standing range: it renames it back to a free
// standing name and leaves it live. It never deletes. A project whose state does not
// carry a generated fixture name (an imported shared fixture, say) is refused with an
// error before any call is made, and so is one that the service shows under another
// name than a fixture's.
func (r *poolProjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var diags diag.Diagnostics
	attr := func(name string) string {
		var value types.String
		diags.Append(req.State.GetAttribute(ctx, path.Root(name), &value)...)
		return value.ValueString()
	}
	id, name := attr("id"), attr("name")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !isPoolFixtureName(name) {
		resp.Diagnostics.AddError("project pool refuses to delete this project",
			fmt.Sprintf("project %q (id %q) is not one the pool leased: it carries no generated fixture name. "+
				"The pool only returns a leased project to the range by rename and deletes nothing. "+
				"No call was made, and the project is left as it is; remove it from the state (a removed block with destroy = false) to forget it.", name, id))
		return
	}
	projectID, err := uuid.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError("project pool", fmt.Sprintf("the project id %q in the state is not a UUID: %v. No call was made.", id, err))
		return
	}
	if r.client == nil {
		resp.Diagnostics.AddError("project pool", "the provider was not configured: no API client to release a project with")
		return
	}
	lock, err := r.poolFileLockFor()
	if err != nil {
		resp.Diagnostics.AddError("project pool", err.Error())
		return
	}
	if _, err := poolReleaseStanding(ctx, r.newAPI(r.client), lock, projectID, r.opts); err != nil {
		resp.Diagnostics.AddError("project pool", err.Error())
	}
}
