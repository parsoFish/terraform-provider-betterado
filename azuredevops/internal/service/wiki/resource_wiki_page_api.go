package wiki

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// wikiPageAddress identifies one wiki page. When Version is set the page lives
// on that branch of a code wiki and every call goes by path with a version
// descriptor, because the id based routes take none. Otherwise the id based
// routes are used, so a page moved outside Terraform is still found.
type wikiPageAddress struct {
	ProjectID string
	WikiID    string
	PageID    int
	Path      string
	Version   string
}

func (a wikiPageAddress) byPath() bool {
	return a.Version != "" && a.Path != ""
}

// wikiVersionDescriptor returns the branch descriptor for a code wiki, or nil
// when no branch is given (project wikis take no descriptor).
func wikiVersionDescriptor(version string) *git.GitVersionDescriptor {
	if version == "" {
		return nil
	}
	vt := git.GitVersionTypeValues.Branch
	return &git.GitVersionDescriptor{
		VersionType: &vt,
		Version:     converter.String(version),
	}
}

// readWikiPage reads one page with its content.
func readWikiPage(ctx context.Context, c azwiki.Client, a wikiPageAddress) (*azwiki.WikiPageResponse, error) {
	if a.byPath() || (a.PageID == 0 && a.Path != "") {
		return c.GetPage(ctx, azwiki.GetPageArgs{
			Project:           converter.String(a.ProjectID),
			WikiIdentifier:    converter.String(a.WikiID),
			Path:              converter.String(a.Path),
			VersionDescriptor: wikiVersionDescriptor(a.Version),
			IncludeContent:    converter.Bool(true),
		})
	}
	return c.GetPageById(ctx, azwiki.GetPageByIdArgs{
		Project:        converter.String(a.ProjectID),
		WikiIdentifier: converter.String(a.WikiID),
		Id:             converter.Int(a.PageID),
		IncludeContent: converter.Bool(true),
	})
}

// moveWikiPage moves a page to newPath and/or newOrder. order may be nil to
// leave the position to the server.
func moveWikiPage(ctx context.Context, c azwiki.Client, a wikiPageAddress, newPath string, order *int, comment *string) error {
	_, err := c.CreatePageMove(ctx, azwiki.CreatePageMoveArgs{
		PageMoveParameters: &azwiki.WikiPageMoveParameters{
			Path:     converter.String(a.Path),
			NewPath:  converter.String(newPath),
			NewOrder: order,
		},
		Project:           converter.String(a.ProjectID),
		WikiIdentifier:    converter.String(a.WikiID),
		Comment:           comment,
		VersionDescriptor: wikiVersionDescriptor(a.Version),
	})
	return err
}

// updateWikiPageContent edits the content of an existing page using the ETag
// as the optimistic lock.
func updateWikiPageContent(ctx context.Context, c azwiki.Client, a wikiPageAddress, content, etag string, comment *string) error {
	params := &azwiki.WikiPageCreateOrUpdateParameters{Content: converter.String(content)}
	if a.byPath() {
		_, err := c.CreateOrUpdatePage(ctx, azwiki.CreateOrUpdatePageArgs{
			Parameters:        params,
			Project:           converter.String(a.ProjectID),
			WikiIdentifier:    converter.String(a.WikiID),
			Path:              converter.String(a.Path),
			Version:           converter.String(etag),
			Comment:           comment,
			VersionDescriptor: wikiVersionDescriptor(a.Version),
		})
		return err
	}
	_, err := c.UpdatePageById(ctx, azwiki.UpdatePageByIdArgs{
		Parameters:     params,
		Project:        converter.String(a.ProjectID),
		WikiIdentifier: converter.String(a.WikiID),
		Id:             converter.Int(a.PageID),
		Version:        converter.String(etag),
		Comment:        comment,
	})
	return err
}

// deleteWikiPage deletes a page.
func deleteWikiPage(ctx context.Context, c azwiki.Client, a wikiPageAddress, comment *string) error {
	if a.byPath() {
		_, err := c.DeletePage(ctx, azwiki.DeletePageArgs{
			Project:           converter.String(a.ProjectID),
			WikiIdentifier:    converter.String(a.WikiID),
			Path:              converter.String(a.Path),
			Comment:           comment,
			VersionDescriptor: wikiVersionDescriptor(a.Version),
		})
		return err
	}
	_, err := c.DeletePageById(ctx, azwiki.DeletePageByIdArgs{
		Project:        converter.String(a.ProjectID),
		WikiIdentifier: converter.String(a.WikiID),
		Id:             converter.Int(a.PageID),
		Comment:        comment,
	})
	return err
}

// wikiPageETag returns the page ETag without surrounding quotes, or "" when the
// response carries none.
func wikiPageETag(result *azwiki.WikiPageResponse) string {
	if result == nil || result.ETag == nil || len(*result.ETag) == 0 {
		return ""
	}
	return strings.Trim(strings.Join(*result.ETag, " "), `\"`)
}

// optionalString returns the model string, or nil when it is null, unknown or
// empty (an empty comment is the same as none).
func optionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil
	}
	return converter.String(v.ValueString())
}

// parseWikiPageID converts the stored page id into the integer the API takes.
func parseWikiPageID(id types.String) (int, error) {
	n, err := strconv.Atoi(id.ValueString())
	if err != nil {
		return 0, fmt.Errorf("parse wiki page ID %q: %w", id.ValueString(), err)
	}
	return n, nil
}

// boolFromPtr maps the API's omitted false flag to false.
func boolFromPtr(b *bool) types.Bool {
	return types.BoolValue(b != nil && *b)
}
