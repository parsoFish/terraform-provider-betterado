package wiki

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

/*
To improve concurrent page api response:
"The wiki page has already been updated by another client, so you cannot update it. Please try again."
Add mutex lock to limit terraform provider concurrent create / update / delete request.
*/
var pageLock = sync.Mutex{}

// Compile-time interface checks.
var (
	_ resource.Resource                = (*WikiPageResource)(nil)
	_ resource.ResourceWithConfigure   = (*WikiPageResource)(nil)
	_ resource.ResourceWithImportState = (*WikiPageResource)(nil)
)

// WikiPageResource is the terraform-plugin-framework implementation of betterado_wiki_page.
type WikiPageResource struct {
	client *client.AggregatedClient
}

// NewWikiPageResource returns a new resource.Resource for betterado_wiki_page.
func NewWikiPageResource() resource.Resource {
	return &WikiPageResource{}
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (r *WikiPageResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_wiki_page"
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (r *WikiPageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// ── State model ───────────────────────────────────────────────────────────────

// wikiPageModel is the Terraform state model for betterado_wiki_page.
type wikiPageModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	WikiID          types.String `tfsdk:"wiki_id"`
	Path            types.String `tfsdk:"path"`
	Content         types.String `tfsdk:"content"`
	Version         types.String `tfsdk:"version"`
	Comment         types.String `tfsdk:"comment"`
	Order           types.Int64  `tfsdk:"order"`
	ETag            types.String `tfsdk:"etag"`
	GitItemPath     types.String `tfsdk:"git_item_path"`
	IsParentPage    types.Bool   `tfsdk:"is_parent_page"`
	IsNonConformant types.Bool   `tfsdk:"is_non_conformant"`
	RemoteURL       types.String `tfsdk:"remote_url"`
}

// address builds the page address from the model. The page id is zero until
// the page exists.
func (m *wikiPageModel) address() (wikiPageAddress, error) {
	a := wikiPageAddress{
		ProjectID: m.ProjectID.ValueString(),
		WikiID:    m.WikiID.ValueString(),
		Path:      m.Path.ValueString(),
		Version:   m.Version.ValueString(),
	}
	if !m.ID.IsNull() && !m.ID.IsUnknown() && m.ID.ValueString() != "" {
		id, err := parseWikiPageID(m.ID)
		if err != nil {
			return a, err
		}
		a.PageID = id
	}
	return a, nil
}

// plannedOrder returns the sibling position the configuration asks for, or nil.
func (m *wikiPageModel) plannedOrder() *int {
	if m.Order.IsNull() || m.Order.IsUnknown() {
		return nil
	}
	return converter.Int(int(m.Order.ValueInt64()))
}

// ── CRUD ──────────────────────────────────────────────────────────────────────

func (r *WikiPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model wikiPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pageLock.Lock()
	defer pageLock.Unlock()

	// For code wikis the ADO API requires a versionDescriptor (branch reference).
	// When the caller supplies a version, include it; otherwise omit and let ADO
	// use the published branch (project wikis do not take a descriptor).
	version := ""
	if !model.Version.IsNull() && !model.Version.IsUnknown() {
		version = model.Version.ValueString()
	}
	result, err := r.client.WikiClient.CreateOrUpdatePage(r.client.Ctx, azwiki.CreateOrUpdatePageArgs{
		Parameters: &azwiki.WikiPageCreateOrUpdateParameters{
			Content: converter.String(model.Content.ValueString()),
		},
		Project:           converter.String(model.ProjectID.ValueString()),
		WikiIdentifier:    converter.String(model.WikiID.ValueString()),
		Path:              converter.String(model.Path.ValueString()),
		Comment:           optionalString(model.Comment),
		VersionDescriptor: wikiVersionDescriptor(version),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating wiki page", err.Error())
		return
	}
	if result == nil || result.Page == nil || result.Page.Id == nil {
		resp.Diagnostics.AddError("Error creating wiki page", "the API response carries no page id")
		return
	}
	model.ID = types.StringValue(strconv.Itoa(*result.Page.Id))
	model.Version = types.StringValue(version)

	addr, err := model.address()
	if err != nil {
		resp.Diagnostics.AddError("Error creating wiki page", err.Error())
		return
	}

	// A new page is appended after its siblings; move it when a position is asked for.
	if order := model.plannedOrder(); order != nil {
		if err := moveWikiPage(r.client.Ctx, r.client.WikiClient, addr, addr.Path, order, optionalString(model.Comment)); err != nil {
			resp.Diagnostics.AddError("Error ordering wiki page", err.Error())
			return
		}
	}

	page, err := readWikiPage(r.client.Ctx, r.client.WikiClient, addr)
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki page after create", err.Error())
		return
	}
	flattenWikiPage(page, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *WikiPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model wikiPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	addr, err := model.address()
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki page", err.Error())
		return
	}

	result, err := readWikiPage(r.client.Ctx, r.client.WikiClient, addr)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading wiki page", err.Error())
		return
	}

	flattenWikiPage(result, &model)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *WikiPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state wikiPageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	addr, err := state.address()
	if err != nil {
		resp.Diagnostics.AddError("Error updating wiki page", err.Error())
		return
	}
	comment := optionalString(plan.Comment)

	pageLock.Lock()
	defer pageLock.Unlock()

	etag := state.ETag.ValueString()
	newPath := plan.Path.ValueString()
	order := plan.plannedOrder()
	pathChanged := newPath != addr.Path
	orderChanged := order != nil && (state.Order.IsNull() || int64(*order) != state.Order.ValueInt64())

	if pathChanged || orderChanged {
		if !orderChanged {
			order = nil
		}
		if err := moveWikiPage(r.client.Ctx, r.client.WikiClient, addr, newPath, order, comment); err != nil {
			resp.Diagnostics.AddError("Error moving wiki page", err.Error())
			return
		}
		addr.Path = newPath
		// A move changes the page version: take the new ETag before editing the content.
		moved, err := readWikiPage(r.client.Ctx, r.client.WikiClient, addr)
		if err != nil {
			resp.Diagnostics.AddError("Error reading wiki page after move", err.Error())
			return
		}
		etag = wikiPageETag(moved)
	}

	if plan.Content.ValueString() != state.Content.ValueString() {
		if err := updateWikiPageContent(r.client.Ctx, r.client.WikiClient, addr, plan.Content.ValueString(), etag, comment); err != nil {
			resp.Diagnostics.AddError("Error updating wiki page", err.Error())
			return
		}
	}

	result, err := readWikiPage(r.client.Ctx, r.client.WikiClient, addr)
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki page after update", err.Error())
		return
	}

	plan.ID = state.ID
	plan.Version = state.Version
	flattenWikiPage(result, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WikiPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model wikiPageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	addr, err := model.address()
	if err != nil {
		resp.Diagnostics.AddError("Error deleting wiki page", err.Error())
		return
	}

	pageLock.Lock()
	defer pageLock.Unlock()

	if err := deleteWikiPage(r.client.Ctx, r.client.WikiClient, addr, optionalString(model.Comment)); err != nil {
		if !utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Error deleting wiki page", err.Error())
		}
	}
}

// ── ImportState ───────────────────────────────────────────────────────────────

// ImportState adopts an existing page by "<project_id>/<wiki_id>/<page_id>".
func (r *WikiPageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, wikiID, pageID, err := parseWikiPageImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}

	// A code wiki page is addressed by its branch: take it from the wiki.
	version := ""
	wikiResp, err := r.client.WikiClient.GetWiki(r.client.Ctx, azwiki.GetWikiArgs{
		Project:        converter.String(projectID),
		WikiIdentifier: converter.String(wikiID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki before import", err.Error())
		return
	}
	if wikiResp != nil && wikiResp.Type != nil && *wikiResp.Type == azwiki.WikiTypeValues.CodeWiki &&
		wikiResp.Versions != nil && len(*wikiResp.Versions) > 0 && (*wikiResp.Versions)[0].Version != nil {
		version = *(*wikiResp.Versions)[0].Version
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wiki_id"), wikiID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.Itoa(pageID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("version"), version)...)
}

// parseWikiPageImportID splits and validates "<project_id>/<wiki_id>/<page_id>".
func parseWikiPageImportID(id string) (projectID, wikiID string, pageID int, err error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 {
		return "", "", 0, fmt.Errorf("expected <project_id>/<wiki_id>/<page_id>, got %q", id)
	}
	if !wikiPageUUIDPattern.MatchString(parts[0]) || !wikiPageUUIDPattern.MatchString(parts[1]) {
		return "", "", 0, fmt.Errorf("project_id and wiki_id must be UUIDs, got %q", id)
	}
	pageID, convErr := strconv.Atoi(parts[2])
	if convErr != nil || pageID <= 0 {
		return "", "", 0, fmt.Errorf("page_id must be a positive integer, got %q", parts[2])
	}
	return parts[0], parts[1], pageID, nil
}

// ── Internal helpers ──────────────────────────────────────────────────────────

// flattenWikiPage maps an API wiki page response into the state model.
func flattenWikiPage(result *azwiki.WikiPageResponse, model *wikiPageModel) {
	if etag := wikiPageETag(result); etag != "" {
		model.ETag = types.StringValue(etag)
	} else if model.ETag.IsNull() || model.ETag.IsUnknown() {
		model.ETag = types.StringValue("")
	}

	// Version is not returned by the API; preserve whatever the user supplied
	// (or empty string if not set) so state does not drift.
	if model.Version.IsNull() || model.Version.IsUnknown() {
		model.Version = types.StringValue("")
	}

	page := result.Page
	if page == nil {
		return
	}
	if page.Content != nil {
		model.Content = types.StringValue(*page.Content)
	}
	if page.Path != nil {
		model.Path = types.StringValue(*page.Path)
	}
	if page.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*page.Id))
	}
	if page.Order != nil {
		model.Order = types.Int64Value(int64(*page.Order))
	} else if model.Order.IsUnknown() {
		model.Order = types.Int64Null()
	}
	model.GitItemPath = types.StringPointerValue(page.GitItemPath)
	model.IsParentPage = boolFromPtr(page.IsParentPage)
	model.IsNonConformant = boolFromPtr(page.IsNonConformant)
	model.RemoteURL = types.StringPointerValue(page.RemoteUrl)
}
