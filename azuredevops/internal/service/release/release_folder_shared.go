package release

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// releaseFolderDefinitionsPageMax bounds the definition-listing loop of the
// delete guard, so a misbehaving continuation token cannot spin forever.
const releaseFolderDefinitionsPageMax = 200

// releaseFolderPathKey normalises a release folder path for comparison: the
// service treats paths case-insensitively and accepts either separator, always
// answers with a leading backslash and no trailing one (the root is a single
// backslash).
func releaseFolderPathKey(p string) string {
	k := strings.ReplaceAll(strings.TrimSpace(p), "/", `\`)
	k = strings.TrimRight(k, `\`)
	if !strings.HasPrefix(k, `\`) {
		k = `\` + k
	}
	if k == `\` {
		return k
	}
	return strings.ToLower(k)
}

// releaseFolderFindExact picks the folder whose path is exactly path out of a
// GetFolders answer. GetFolders is a prefix query (the root path returns every
// folder of the project), so the first element is not necessarily the folder
// asked for. It returns nil when no folder matches.
func releaseFolderFindExact(folders *[]releaseapi.Folder, path string) *releaseapi.Folder {
	if folders == nil {
		return nil
	}
	want := releaseFolderPathKey(path)
	for i := range *folders {
		f := &(*folders)[i]
		if f.Path != nil && releaseFolderPathKey(*f.Path) == want {
			return f
		}
	}
	return nil
}

// releaseFolderIdentityName returns the display name of an identity reference,
// or "" when the service sent none (a folder never changed has no last-changed
// identity).
func releaseFolderIdentityName(ref *webapi.IdentityRef) string {
	if ref == nil || ref.DisplayName == nil {
		return ""
	}
	return *ref.DisplayName
}

// releaseFolderTimestamp renders a service timestamp as RFC 3339 in UTC, or ""
// when the service sent none or its zero value (a folder never changed reports
// 0001-01-01).
func releaseFolderTimestamp(t *azuredevops.Time) string {
	if t == nil || t.Time.IsZero() {
		return ""
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

// releaseFolderMeta is the server-computed metadata of a folder.
type releaseFolderMeta struct {
	CreatedBy       types.String
	CreatedOn       types.String
	LastChangedBy   types.String
	LastChangedDate types.String
}

// releaseFolderMetaFromAPI maps the computed fields of an API folder.
func releaseFolderMetaFromAPI(f *releaseapi.Folder) releaseFolderMeta {
	return releaseFolderMeta{
		CreatedBy:       types.StringValue(releaseFolderIdentityName(f.CreatedBy)),
		CreatedOn:       types.StringValue(releaseFolderTimestamp(f.CreatedOn)),
		LastChangedBy:   types.StringValue(releaseFolderIdentityName(f.LastChangedBy)),
		LastChangedDate: types.StringValue(releaseFolderTimestamp(f.LastChangedDate)),
	}
}

// releaseFolderDefinitionsUnder lists the names of the release definitions that
// live in the folder at path or in a folder below it. Destroying a folder makes
// the service delete all of them.
func releaseFolderDefinitionsUnder(ctx context.Context, c releaseapi.Client, projectID, path string) ([]string, error) {
	root := releaseFolderPathKey(path)
	var names []string
	var token *string
	for page := 0; page < releaseFolderDefinitionsPageMax; page++ {
		resp, err := c.GetReleaseDefinitions(ctx, releaseapi.GetReleaseDefinitionsArgs{
			Project:           &projectID,
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		if resp == nil {
			return names, nil
		}
		for _, d := range resp.Value {
			if d.Path == nil {
				continue
			}
			dp := releaseFolderPathKey(*d.Path)
			if root == `\` || dp == root || strings.HasPrefix(dp, root+`\`) {
				name := "(unnamed)"
				if d.Name != nil {
					name = *d.Name
				}
				names = append(names, name)
			}
		}
		if resp.ContinuationToken == "" {
			return names, nil
		}
		next := resp.ContinuationToken
		token = &next
	}
	return nil, fmt.Errorf("listing release definitions did not finish within %d pages", releaseFolderDefinitionsPageMax)
}
