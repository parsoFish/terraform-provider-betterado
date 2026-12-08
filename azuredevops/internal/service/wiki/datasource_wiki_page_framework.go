package wiki

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*WikiPageDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*WikiPageDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*WikiPageDataSource)(nil)
)

// WikiPageDataSource is the terraform-plugin-framework implementation of the
// betterado_wiki_page data source.
type WikiPageDataSource struct {
	client *client.AggregatedClient
}

// NewWikiPageDataSource returns a new datasource.DataSource for betterado_wiki_page.
func NewWikiPageDataSource() datasource.DataSource {
	return &WikiPageDataSource{}
}

// wikiPageDataSourceModel is the state model of the betterado_wiki_page data source.
type wikiPageDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	WikiID          types.String `tfsdk:"wiki_id"`
	Path            types.String `tfsdk:"path"`
	Version         types.String `tfsdk:"version"`
	RecursionLevel  types.String `tfsdk:"recursion_level"`
	Content         types.String `tfsdk:"content"`
	ETag            types.String `tfsdk:"etag"`
	GitItemPath     types.String `tfsdk:"git_item_path"`
	IsParentPage    types.Bool   `tfsdk:"is_parent_page"`
	IsNonConformant types.Bool   `tfsdk:"is_non_conformant"`
	Order           types.Int64  `tfsdk:"order"`
	RemoteURL       types.String `tfsdk:"remote_url"`
	SubPages        types.List   `tfsdk:"sub_pages"`
}

// wikiSubPageAttrTypes is the object type of one entry of sub_pages.
var wikiSubPageAttrTypes = map[string]attr.Type{
	"id":             types.StringType,
	"path":           types.StringType,
	"order":          types.Int64Type,
	"git_item_path":  types.StringType,
	"is_parent_page": types.BoolType,
	"remote_url":     types.StringType,
}

// wikiPageRecursionLevels are the recursion levels the wiki pages API honours.
var wikiPageRecursionLevels = []string{
	string(git.VersionControlRecursionTypeValues.None),
	string(git.VersionControlRecursionTypeValues.OneLevel),
	string(git.VersionControlRecursionTypeValues.Full),
}

func (d *WikiPageDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_wiki_page"
}

func (d *WikiPageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuid := validate.UUIDStringCanonical()
	resp.Schema = schema.Schema{
		Description: "Use this data source to read a page of an Azure DevOps wiki, by path or by page id.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Description: "The ID of the project that holds the wiki.",
				Required:    true,
				Validators:  []validator.String{uuid},
			},
			"wiki_id": schema.StringAttribute{
				Description: "The ID of the wiki that holds the page.",
				Required:    true,
				Validators:  []validator.String{uuid},
			},
			"id": schema.StringAttribute{
				Description: "The numeric ID of the page. Set it to look the page up by id; exactly one of `id` and `path` is required.",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"path": schema.StringAttribute{
				Description: "The path of the page, for example `/Parent/Child`. Set it to look the page up by path; exactly one of `id` and `path` is required.",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"version": schema.StringAttribute{
				Description: "The branch of a code wiki to read the page from. Only valid together with `path`; defaults to the branch the wiki is published from.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"recursion_level": schema.StringAttribute{
				Description: "How many levels of sub-pages to return in `sub_pages`: `none` (default), `oneLevel` or `full`.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.OneOf(wikiPageRecursionLevels...)},
			},
			"content": schema.StringAttribute{
				Description: "The markdown content of the page.",
				Computed:    true,
			},
			"etag": schema.StringAttribute{
				Description: "The ETag (version) of the page.",
				Computed:    true,
			},
			"git_item_path": schema.StringAttribute{
				Description: "The path of the git item that backs the page in the wiki repository.",
				Computed:    true,
			},
			"is_parent_page": schema.BoolAttribute{
				Description: "True when the page has sub-pages.",
				Computed:    true,
			},
			"is_non_conformant": schema.BoolAttribute{
				Description: "True when the page name or its entry in the order file violates the wiki naming rules.",
				Computed:    true,
			},
			"order": schema.Int64Attribute{
				Description: "The position of the page among its siblings (zero based).",
				Computed:    true,
			},
			"remote_url": schema.StringAttribute{
				Description: "The URL of the page in the Azure DevOps web portal.",
				Computed:    true,
			},
			"sub_pages": schema.ListNestedAttribute{
				Description: "The descendants of the page down to `recursion_level`, parents before their children. Empty when `recursion_level` is `none`.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.StringAttribute{Computed: true, Description: "The page ID, when the API returns one for the sub-page."},
						"path":           schema.StringAttribute{Computed: true, Description: "The path of the sub-page."},
						"order":          schema.Int64Attribute{Computed: true, Description: "The position of the sub-page among its siblings."},
						"git_item_path":  schema.StringAttribute{Computed: true, Description: "The path of the git item that backs the sub-page."},
						"is_parent_page": schema.BoolAttribute{Computed: true, Description: "True when the sub-page has sub-pages."},
						"remote_url":     schema.StringAttribute{Computed: true, Description: "The URL of the sub-page in the web portal."},
					},
				},
			},
		},
	}
}

func (d *WikiPageDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("path")),
		datasourcevalidator.Conflicting(path.MatchRoot("id"), path.MatchRoot("version")),
	}
}

func (d *WikiPageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = agg
}

func (d *WikiPageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model wikiPageDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var recursion *git.VersionControlRecursionType
	if !model.RecursionLevel.IsNull() && !model.RecursionLevel.IsUnknown() {
		level := git.VersionControlRecursionType(model.RecursionLevel.ValueString())
		recursion = &level
	}

	var (
		result *azwiki.WikiPageResponse
		err    error
	)
	project := converter.String(model.ProjectID.ValueString())
	wikiID := converter.String(model.WikiID.ValueString())
	if !model.ID.IsNull() && !model.ID.IsUnknown() {
		id, convErr := parseWikiPageID(model.ID)
		if convErr != nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid page id", convErr.Error())
			return
		}
		result, err = d.client.WikiClient.GetPageById(d.client.Ctx, azwiki.GetPageByIdArgs{
			Project:        project,
			WikiIdentifier: wikiID,
			Id:             converter.Int(id),
			RecursionLevel: recursion,
			IncludeContent: converter.Bool(true),
		})
	} else {
		version := ""
		if !model.Version.IsNull() && !model.Version.IsUnknown() {
			version = model.Version.ValueString()
		}
		result, err = d.client.WikiClient.GetPage(d.client.Ctx, azwiki.GetPageArgs{
			Project:           project,
			WikiIdentifier:    wikiID,
			Path:              converter.String(model.Path.ValueString()),
			RecursionLevel:    recursion,
			VersionDescriptor: wikiVersionDescriptor(version),
			IncludeContent:    converter.Bool(true),
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading wiki page", err.Error())
		return
	}
	if result == nil || result.Page == nil {
		resp.Diagnostics.AddError("Error reading wiki page", "the API returned no page")
		return
	}

	resp.Diagnostics.Append(flattenWikiPageDataSource(ctx, result, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenWikiPageDataSource maps an API page response into the data source model.
func flattenWikiPageDataSource(_ context.Context, result *azwiki.WikiPageResponse, model *wikiPageDataSourceModel) (diags diag.Diagnostics) {
	page := result.Page
	model.ETag = types.StringValue(wikiPageETag(result))
	model.Content = types.StringPointerValue(page.Content)
	model.Path = types.StringPointerValue(page.Path)
	if page.Id != nil {
		model.ID = types.StringValue(strconv.Itoa(*page.Id))
	} else if model.ID.IsUnknown() {
		model.ID = types.StringNull()
	}
	model.GitItemPath = types.StringPointerValue(page.GitItemPath)
	model.IsParentPage = boolFromPtr(page.IsParentPage)
	model.IsNonConformant = boolFromPtr(page.IsNonConformant)
	model.RemoteURL = types.StringPointerValue(page.RemoteUrl)
	if page.Order != nil {
		model.Order = types.Int64Value(int64(*page.Order))
	} else {
		model.Order = types.Int64Null()
	}

	var flat []attr.Value
	if page.SubPages != nil {
		collectSubPages(*page.SubPages, &flat)
	}
	list, listDiags := types.ListValue(types.ObjectType{AttrTypes: wikiSubPageAttrTypes}, flat)
	diags.Append(listDiags...)
	model.SubPages = list
	return diags
}

// collectSubPages flattens a page tree depth first, parents before children.
func collectSubPages(pages []azwiki.WikiPage, out *[]attr.Value) {
	for _, p := range pages {
		id := types.StringNull()
		if p.Id != nil {
			id = types.StringValue(strconv.Itoa(*p.Id))
		}
		order := types.Int64Null()
		if p.Order != nil {
			order = types.Int64Value(int64(*p.Order))
		}
		*out = append(*out, types.ObjectValueMust(wikiSubPageAttrTypes, map[string]attr.Value{
			"id":             id,
			"path":           types.StringPointerValue(p.Path),
			"order":          order,
			"git_item_path":  types.StringPointerValue(p.GitItemPath),
			"is_parent_page": boolFromPtr(p.IsParentPage),
			"remote_url":     types.StringPointerValue(p.RemoteUrl),
		}))
		if p.SubPages != nil {
			collectSubPages(*p.SubPages, out)
		}
	}
}
