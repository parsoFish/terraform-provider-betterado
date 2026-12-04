package git

import (
	"context"
	"fmt"
	"math"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryTreeDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryTreeDataSource{}
)

var gitTreeObjectIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// gitTreeSize converts the API's unsigned size to the schema's int64, saturating
// rather than wrapping a value above the int64 range.
func gitTreeSize(size *uint64) int64 {
	if size == nil {
		return 0
	}
	if *size > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(*size)
}

// NewGitRepositoryTreeDataSource returns the betterado_git_repository_tree data source.
func NewGitRepositoryTreeDataSource() datasource.DataSource {
	return &gitRepositoryTreeDataSource{}
}

// gitRepositoryTreeDataSource reads the entries of a Git tree object.
type gitRepositoryTreeDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryTreeDataModel struct {
	ID           types.String `tfsdk:"id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	ProjectID    types.String `tfsdk:"project_id"`
	ObjectID     types.String `tfsdk:"object_id"`
	Recursive    types.Bool   `tfsdk:"recursive"`
	Size         types.Int64  `tfsdk:"size"`
	URL          types.String `tfsdk:"url"`
	TreeEntries  types.List   `tfsdk:"tree_entries"`
}

var gitRepositoryTreeEntryAttrTypes = map[string]attr.Type{
	"relative_path":   types.StringType,
	"git_object_type": types.StringType,
	"mode":            types.StringType,
	"object_id":       types.StringType,
	"size":            types.Int64Type,
	"url":             types.StringType,
}

func (d *gitRepositoryTreeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_tree"
}

func (d *gitRepositoryTreeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the entries of a Git tree object (a folder) by its object ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The repository ID and the object ID of the tree.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the repository.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project that holds the repository.",
			},
			"object_id": schema.StringAttribute{
				Required:    true,
				Description: "The SHA1 object ID of the tree, as reported by `betterado_git_repository_items` for a folder.",
				Validators:  []validator.String{stringvalidator.RegexMatches(gitTreeObjectIDPattern, "must be a 40 character hexadecimal SHA1")},
			},
			"recursive": schema.BoolAttribute{
				Optional:    true,
				Description: "Include the entries of the trees underneath this tree. Defaults to false.",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "The sum of the sizes of all children, in bytes.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "REST API URL of the tree.",
			},
			"tree_entries": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The blobs and trees under the tree, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"relative_path":   schema.StringAttribute{Computed: true, Description: "The path of the entry relative to the tree."},
						"git_object_type": schema.StringAttribute{Computed: true, Description: "`blob` for a file, `tree` for a folder."},
						"mode":            schema.StringAttribute{Computed: true, Description: "The file mode as an octal string."},
						"object_id":       schema.StringAttribute{Computed: true, Description: "The SHA1 object ID of the entry."},
						"size":            schema.Int64Attribute{Computed: true, Description: "The size of the content in bytes."},
						"url":             schema.StringAttribute{Computed: true, Description: "REST API URL of the entry."},
					},
				},
			},
		},
	}
}

func (d *gitRepositoryTreeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitListingConfigure(req)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitRepositoryTreeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		gitListingNotConfigured(&resp.Diagnostics)
		return
	}
	var config gitRepositoryTreeDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID, sha := config.RepositoryID.ValueString(), config.ObjectID.ValueString()
	args := git.GetTreeArgs{
		RepositoryId: &repoID,
		Sha1:         &sha,
		Project:      gitListingProject(config.ProjectID.ValueString()),
	}
	if !config.Recursive.IsNull() && !config.Recursive.IsUnknown() {
		args.Recursive = converter.Bool(config.Recursive.ValueBool())
	}
	tree, err := d.client.GitReposClient.GetTree(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Tree not found", fmt.Sprintf("Tree %q was not found in repository %q: %v", sha, repoID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading tree", fmt.Sprintf("Reading tree %q of repository %q failed: %v", sha, repoID, err))
		return
	}
	if tree == nil {
		resp.Diagnostics.AddError("Error reading tree", fmt.Sprintf("The service returned no tree for %q in repository %q", sha, repoID))
		return
	}

	entries, diags := flattenGitRepositoryTreeEntries(tree.TreeEntries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := config
	state.ID = types.StringValue(repoID + ":" + sha)
	state.Size = types.Int64Value(gitTreeSize(tree.Size))
	state.URL = types.StringValue(converter.ToString(tree.Url, ""))
	state.TreeEntries = entries
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenGitRepositoryTreeEntries maps API tree entries to the nested list.
func flattenGitRepositoryTreeEntries(entries *[]git.GitTreeEntryRef) (types.List, diag.Diagnostics) {
	values := make([]attr.Value, 0)
	if entries != nil {
		for _, entry := range *entries {
			objectType := ""
			if entry.GitObjectType != nil {
				objectType = string(*entry.GitObjectType)
			}
			values = append(values, types.ObjectValueMust(gitRepositoryTreeEntryAttrTypes, map[string]attr.Value{
				"relative_path":   types.StringValue(converter.ToString(entry.RelativePath, "")),
				"git_object_type": types.StringValue(objectType),
				"mode":            types.StringValue(converter.ToString(entry.Mode, "")),
				"object_id":       types.StringValue(converter.ToString(entry.ObjectId, "")),
				"size":            types.Int64Value(gitTreeSize(entry.Size)),
				"url":             types.StringValue(converter.ToString(entry.Url, "")),
			}))
		}
	}
	return types.ListValue(types.ObjectType{AttrTypes: gitRepositoryTreeEntryAttrTypes}, values)
}
