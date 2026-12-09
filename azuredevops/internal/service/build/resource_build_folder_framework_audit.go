package build

// resource_build_folder_framework_audit.go — the server-computed audit fields of a
// build folder (created_by, created_on, last_changed_by, last_changed_date), the
// folder identity helpers and the bounded wait used after a write, shared by
// betterado_build_folder and data.betterado_build_folder.
//
// No build tag on this production file — only _test.go files carry //go:build.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Bounds of the wait for a folder write to become readable. Variables so the unit
// tests can shorten them.
var (
	buildFolderSettleTimeout  time.Duration // zero: the retry package's default
	buildFolderSettleInterval time.Duration // zero: the retry package's default
)

// buildFolderIdentityAttrTypes is the object type of the identity attributes.
var buildFolderIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
	"descriptor":   types.StringType,
}

func buildFolderResourceIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
		"display_name": schema.StringAttribute{Computed: true, Description: "The display name."},
		"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address or principal name)."},
		"descriptor":   schema.StringAttribute{Computed: true, Description: "The subject descriptor."},
	}
}

func buildFolderDataSourceIdentityAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"id":           dsschema.StringAttribute{Computed: true, Description: "The identity ID."},
		"display_name": dsschema.StringAttribute{Computed: true, Description: "The display name."},
		"unique_name":  dsschema.StringAttribute{Computed: true, Description: "The unique name (sign-in address or principal name)."},
		"descriptor":   dsschema.StringAttribute{Computed: true, Description: "The subject descriptor."},
	}
}

// buildFolderStringPtr maps an optional API string to a framework value.
func buildFolderStringPtr(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// buildFolderIdentity flattens an identity reference; nil yields a null object.
func buildFolderIdentity(ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(buildFolderIdentityAttrTypes), nil
	}
	return types.ObjectValue(buildFolderIdentityAttrTypes, map[string]attr.Value{
		"id":           buildFolderStringPtr(ref.Id),
		"display_name": buildFolderStringPtr(ref.DisplayName),
		"unique_name":  buildFolderStringPtr(ref.UniqueName),
		"descriptor":   buildFolderStringPtr(ref.Descriptor),
	})
}

// buildFolderTime renders an API time as RFC 3339 in UTC; nil yields null.
func buildFolderTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// buildFolderID is the resource ID: the project ID and the folder path, the same
// shape the import accepts. A project ID alone is shared by every folder of a project.
func buildFolderID(projectID, path string) string {
	return projectID + "/" + path
}

// buildFolderPathKey normalises a folder path for comparison: the service ignores
// case and a trailing separator.
func buildFolderPathKey(path string) string {
	return strings.ToLower(strings.TrimRight(path, `\`))
}

// buildFolderSelect picks the folder the path names from a GetFolders answer. The
// route returns the folder and everything below it, so the first element is not
// necessarily the folder asked for.
func buildFolderSelect(folders *[]build.Folder, path string) *build.Folder {
	if folders == nil {
		return nil
	}
	want := buildFolderPathKey(path)
	for i := range *folders {
		f := &(*folders)[i]
		if f.Path != nil && buildFolderPathKey(*f.Path) == want {
			return f
		}
	}
	return nil
}

// buildFolderGet reads the folder at path. A missing folder (404, or an answer that
// does not hold the path) yields (nil, nil); any other error is returned.
func buildFolderGet(c *client.AggregatedClient, projectID, path string) (*build.Folder, error) {
	folders, err := c.BuildClient.GetFolders(c.Ctx, build.GetFoldersArgs{
		Project: &projectID,
		Path:    &path,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return buildFolderSelect(folders, path), nil
}

// buildFolderAudit is the audit part of a folder as framework values.
type buildFolderAudit struct {
	CreatedBy       types.Object
	CreatedOn       types.String
	LastChangedBy   types.Object
	LastChangedDate types.String
}

// buildFolderAuditOf flattens the audit fields of a folder.
func buildFolderAuditOf(f *build.Folder) (buildFolderAudit, diag.Diagnostics) {
	var diags diag.Diagnostics
	createdBy, d := buildFolderIdentity(f.CreatedBy)
	diags.Append(d...)
	changedBy, d := buildFolderIdentity(f.LastChangedBy)
	diags.Append(d...)
	return buildFolderAudit{
		CreatedBy:       createdBy,
		CreatedOn:       buildFolderTime(f.CreatedOn),
		LastChangedBy:   changedBy,
		LastChangedDate: buildFolderTime(f.LastChangedDate),
	}, diags
}

// buildFolderComplete reports whether a folder answer carries what state needs: its
// path and creation time. The last-changed fields are absent until the folder has
// been changed after creation, so they cannot be required.
func buildFolderComplete(f *build.Folder) bool {
	return f != nil && f.Path != nil && f.CreatedOn != nil
}

// buildFolderDescriptionIs reports whether the folder's description is want (an
// absent description counts as empty).
func buildFolderDescriptionIs(f *build.Folder, want string) bool {
	got := ""
	if f.Description != nil {
		got = *f.Description
	}
	return got == want
}

// buildFolderAwait polls the folder until accept is satisfied. The service is
// eventually consistent: a read straight after a write can still serve the old
// folder. It gives up with a clear error after buildFolderSettleTimeout, or when
// ctx ends.
func buildFolderAwait(ctx context.Context, c *client.AggregatedClient, projectID, path string, accept func(*build.Folder) bool) (*build.Folder, error) {
	f, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("build folder %q to reflect the write", path),
		Timeout:  buildFolderSettleTimeout,
		Interval: buildFolderSettleInterval,
	}, func(context.Context) (*build.Folder, bool, error) {
		f, err := buildFolderGet(c, projectID, path)
		if err != nil {
			return nil, false, err
		}
		return f, f != nil && accept(f), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("build folder %q did not reflect the write within %s", path, t.Timeout)
		})
	}
	return f, nil
}
