package git

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &gitRepositoryItemsDataSource{}
	_ datasource.DataSourceWithConfigure        = &gitRepositoryItemsDataSource{}
	_ datasource.DataSourceWithConfigValidators = &gitRepositoryItemsDataSource{}
)

const (
	gitItemsDefaultScopePath      = "/"
	gitItemsDefaultRecursionLevel = "oneLevel"
)

var (
	gitItemsRecursionLevels = []string{"none", "oneLevel", "oneLevelPlusNestedEmptyFolders", "full"}
	gitItemsVersionTypes    = []string{"branch", "tag", "commit"}
	gitItemsAbsolutePath    = regexp.MustCompile(`^/`)
)

// NewGitRepositoryItemsDataSource returns the betterado_git_repository_items data source.
func NewGitRepositoryItemsDataSource() datasource.DataSource {
	return &gitRepositoryItemsDataSource{}
}

// gitRepositoryItemsDataSource lists the files and folders of a repository.
type gitRepositoryItemsDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryItemsDataModel struct {
	ID             types.String `tfsdk:"id"`
	RepositoryID   types.String `tfsdk:"repository_id"`
	ProjectID      types.String `tfsdk:"project_id"`
	ScopePath      types.String `tfsdk:"scope_path"`
	Paths          types.Set    `tfsdk:"paths"`
	RecursionLevel types.String `tfsdk:"recursion_level"`
	VersionType    types.String `tfsdk:"version_type"`
	Version        types.String `tfsdk:"version"`
	Items          types.List   `tfsdk:"items"`
}

var gitRepositoryItemAttrTypes = map[string]attr.Type{
	"path":            types.StringType,
	"is_folder":       types.BoolType,
	"is_symlink":      types.BoolType,
	"git_object_type": types.StringType,
	"object_id":       types.StringType,
	"commit_id":       types.StringType,
	"url":             types.StringType,
}

func (d *gitRepositoryItemsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_items"
}

func (d *gitRepositoryItemsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the files and folders of a Git repository: path, type, object ID and commit ID of each item. " +
			"List a folder with `scope_path`, or fetch the metadata of a set of paths with `paths`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The repository ID, the scope and the version the listing was read at.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project that holds the repository. Required when `repository_id` is a name.",
			},
			"scope_path": schema.StringAttribute{
				Optional:    true,
				Description: "The folder (or file) to list, starting with `/`. Defaults to `/`, the repository root. Conflicts with `paths`.",
				Validators:  []validator.String{stringvalidator.RegexMatches(gitItemsAbsolutePath, "must start with /")},
			},
			"paths": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "A set of paths to fetch, each starting with `/`, read in one batch request. Conflicts with `scope_path`.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(gitItemsAbsolutePath, "must start with /")),
				},
			},
			"recursion_level": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How far below each path to list: `none`, `oneLevel`, `oneLevelPlusNestedEmptyFolders` or `full`. Defaults to `oneLevel`.",
				Validators:  []validator.String{stringvalidator.OneOf(gitItemsRecursionLevels...)},
			},
			"version_type": schema.StringAttribute{
				Optional:    true,
				Description: "How `version` is interpreted: `branch`, `tag` or `commit`. Defaults to the repository's default branch when both are unset.",
				Validators: []validator.String{
					stringvalidator.OneOf(gitItemsVersionTypes...),
					stringvalidator.AlsoRequires(path.MatchRoot("version")),
				},
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "The branch name, tag name or commit ID to read the items at.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("version_type")),
				},
			},
			"items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The items found, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"path":            schema.StringAttribute{Computed: true, Description: "The full path of the item."},
						"is_folder":       schema.BoolAttribute{Computed: true, Description: "True when the item is a folder."},
						"is_symlink":      schema.BoolAttribute{Computed: true, Description: "True when the item is a symbolic link."},
						"git_object_type": schema.StringAttribute{Computed: true, Description: "The Git object type: `tree` for a folder, `blob` for a file."},
						"object_id":       schema.StringAttribute{Computed: true, Description: "The SHA1 object ID of the item."},
						"commit_id":       schema.StringAttribute{Computed: true, Description: "The SHA1 of the commit the item was read at."},
						"url":             schema.StringAttribute{Computed: true, Description: "REST API URL of the item."},
					},
				},
			},
		},
	}
}

// ConfigValidators rejects a request that sets both ways of naming the items.
func (d *gitRepositoryItemsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("scope_path"), path.MatchRoot("paths")),
	}
}

func (d *gitRepositoryItemsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitListingConfigure(req)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitRepositoryItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		gitListingNotConfigured(&resp.Diagnostics)
		return
	}
	var config gitRepositoryItemsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := config.RepositoryID.ValueString()
	project := gitListingProject(config.ProjectID.ValueString())
	level := gitItemsDefaultRecursionLevel
	if !config.RecursionLevel.IsNull() && !config.RecursionLevel.IsUnknown() {
		level = config.RecursionLevel.ValueString()
	}
	versionType, version := gitItemsVersion(config)

	var items []git.GitItem
	scope := gitItemsDefaultScopePath
	if !config.Paths.IsNull() && !config.Paths.IsUnknown() {
		var paths []string
		resp.Diagnostics.Append(config.Paths.ElementsAs(ctx, &paths, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		sort.Strings(paths)
		scope = strings.Join(paths, ",")
		batch, err := d.client.GitReposClient.GetItemsBatch(ctx, git.GetItemsBatchArgs{
			RepositoryId: &repoID,
			Project:      project,
			RequestData:  gitItemsBatchRequest(paths, level, versionType, version),
		})
		if err != nil {
			gitItemsReadError(&resp.Diagnostics, repoID, err)
			return
		}
		if batch != nil {
			for _, group := range *batch {
				items = append(items, group...)
			}
		}
	} else {
		if !config.ScopePath.IsNull() && !config.ScopePath.IsUnknown() {
			scope = config.ScopePath.ValueString()
		}
		list, err := d.client.GitReposClient.GetItems(ctx, gitItemsListArgs(repoID, project, scope, level, versionType, version))
		if err != nil {
			gitItemsReadError(&resp.Diagnostics, repoID, err)
			return
		}
		if list != nil {
			items = *list
		}
	}

	flattened, diags := flattenGitRepositoryItems(items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := config
	state.ID = types.StringValue(fmt.Sprintf("%s:%s:%s:%s", repoID, scope, versionType, version))
	state.RecursionLevel = types.StringValue(level)
	state.Items = flattened
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// gitItemsReadError reports a failed items request, naming the repository on a 404.
func gitItemsReadError(diags *diag.Diagnostics, repoID string, err error) {
	if utils.ResponseWasNotFound(err) {
		diags.AddError("Items not found", gitListingNotFoundHint("List items", repoID, err))
		return
	}
	diags.AddError("Error listing items", fmt.Sprintf("Listing items of repository %q failed: %v", repoID, err))
}

// gitItemsVersion returns the configured version type and the version, both empty
// when the listing should use the repository's default branch.
func gitItemsVersion(config gitRepositoryItemsDataModel) (string, string) {
	if config.VersionType.IsNull() || config.VersionType.IsUnknown() || config.Version.IsNull() || config.Version.IsUnknown() {
		return "", ""
	}
	version := config.Version.ValueString()
	if config.VersionType.ValueString() == "branch" {
		version = shortBranchName(version)
	}
	return config.VersionType.ValueString(), version
}

// gitItemsListArgs builds the single-scope request.
func gitItemsListArgs(repoID string, project *string, scope, level, versionType, version string) git.GetItemsArgs {
	recursion := git.VersionControlRecursionType(level)
	args := git.GetItemsArgs{
		RepositoryId:   &repoID,
		Project:        project,
		ScopePath:      &scope,
		RecursionLevel: &recursion,
	}
	if versionType != "" {
		vt := git.GitVersionType(versionType)
		args.VersionDescriptor = &git.GitVersionDescriptor{VersionType: &vt, Version: &version}
	}
	return args
}

// gitItemsBatchRequest builds the batch request: one descriptor per path.
func gitItemsBatchRequest(paths []string, level, versionType, version string) *git.GitItemRequestData {
	descriptors := make([]git.GitItemDescriptor, 0, len(paths))
	for _, p := range paths {
		itemPath := p
		recursion := git.VersionControlRecursionType(level)
		descriptor := git.GitItemDescriptor{Path: &itemPath, RecursionLevel: &recursion}
		if versionType != "" {
			vt := git.GitVersionType(versionType)
			v := version
			descriptor.VersionType = &vt
			descriptor.Version = &v
		}
		descriptors = append(descriptors, descriptor)
	}
	return &git.GitItemRequestData{ItemDescriptors: &descriptors}
}

// flattenGitRepositoryItems maps API items to the nested list.
func flattenGitRepositoryItems(items []git.GitItem) (types.List, diag.Diagnostics) {
	values := make([]attr.Value, 0, len(items))
	for _, item := range items {
		objectType := ""
		if item.GitObjectType != nil {
			objectType = string(*item.GitObjectType)
		}
		values = append(values, types.ObjectValueMust(gitRepositoryItemAttrTypes, map[string]attr.Value{
			"path":            types.StringValue(converter.ToString(item.Path, "")),
			"is_folder":       types.BoolValue(converter.ToBool(item.IsFolder, false)),
			"is_symlink":      types.BoolValue(converter.ToBool(item.IsSymLink, false)),
			"git_object_type": types.StringValue(objectType),
			"object_id":       types.StringValue(converter.ToString(item.ObjectId, "")),
			"commit_id":       types.StringValue(converter.ToString(item.CommitId, "")),
			"url":             types.StringValue(converter.ToString(item.Url, "")),
		}))
	}
	return types.ListValue(types.ObjectType{AttrTypes: gitRepositoryItemAttrTypes}, values)
}
