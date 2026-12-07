package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &gitRepositoryBranchesDataSource{}
	_ datasource.DataSourceWithConfigure        = &gitRepositoryBranchesDataSource{}
	_ datasource.DataSourceWithConfigValidators = &gitRepositoryBranchesDataSource{}
)

// NewGitRepositoryBranchesDataSource returns the betterado_git_repository_branches data source.
func NewGitRepositoryBranchesDataSource() datasource.DataSource {
	return &gitRepositoryBranchesDataSource{}
}

type gitRepositoryBranchesDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryBranchesModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	RepositoryID    types.String `tfsdk:"repository_id"`
	BaseVersion     types.String `tfsdk:"base_version"`
	BaseVersionType types.String `tfsdk:"base_version_type"`
	Branches        types.List   `tfsdk:"branches"`
}

// gitRepositoryBranchesItemAttrTypes is the shape of one branch.
var gitRepositoryBranchesItemAttrTypes = map[string]attr.Type{
	"name":            types.StringType,
	"commit_id":       types.StringType,
	"ahead_count":     types.Int64Type,
	"behind_count":    types.Int64Type,
	"is_base_version": types.BoolType,
}

func (d *gitRepositoryBranchesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_branches"
}

func (d *gitRepositoryBranchesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Lists the branches of a Git repository with the commit each points to and how far each is ahead of or " +
			"behind a base version (the default branch unless `base_version` is set).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<repository_id>/branches`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the repository.",
				Validators:  nonEmpty,
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository.",
				Validators:  nonEmpty,
			},
			"base_version": schema.StringAttribute{
				Optional:    true,
				Description: "The branch, tag or commit the branches are compared with. The default branch when it is not set.",
				Validators:  nonEmpty,
			},
			"base_version_type": schema.StringAttribute{
				Optional:    true,
				Description: "What `base_version` names: `branch` (the default), `tag` or `commit`. Only with `base_version`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(git.GitVersionTypeValues.Branch),
					string(git.GitVersionTypeValues.Tag),
					string(git.GitVersionTypeValues.Commit),
				)},
			},
			"branches": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The branches of the repository, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":            schema.StringAttribute{Computed: true, Description: "The name of the branch, without the `refs/heads/` prefix."},
						"commit_id":       schema.StringAttribute{Computed: true, Description: "The ID of the commit the branch points to."},
						"ahead_count":     schema.Int64Attribute{Computed: true, Description: "How many commits the branch is ahead of the base version."},
						"behind_count":    schema.Int64Attribute{Computed: true, Description: "How many commits the branch is behind the base version."},
						"is_base_version": schema.BoolAttribute{Computed: true, Description: "Whether this is the base version the branches are compared with."},
					},
				},
			},
		},
	}
}

// ConfigValidators refuses a base_version_type without the base_version it describes.
func (d *gitRepositoryBranchesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		gitRepositoryBranchesTypeNeedsVersion{},
	}
}

// gitRepositoryBranchesTypeNeedsVersion is the validator that base_version_type needs base_version.
type gitRepositoryBranchesTypeNeedsVersion struct{}

func (gitRepositoryBranchesTypeNeedsVersion) Description(context.Context) string {
	return "base_version_type can only be set together with base_version"
}

func (v gitRepositoryBranchesTypeNeedsVersion) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitRepositoryBranchesTypeNeedsVersion) ValidateDataSource(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var version, versionType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("base_version"), &version)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("base_version_type"), &versionType)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !versionType.IsNull() && !versionType.IsUnknown() && version.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("base_version_type"), "Missing base_version", "base_version_type can only be set together with base_version.")
	}
}

func (d *gitRepositoryBranchesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

// gitRepositoryBranchesInt64 is a count the service may leave out: 0 then.
func gitRepositoryBranchesInt64(n *int) types.Int64 {
	if n == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(int64(*n))
}

func (d *gitRepositoryBranchesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitRepositoryBranchesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, v := range map[string]types.String{"project_id": config.ProjectID, "repository_id": config.RepositoryID} {
		if strings.TrimSpace(v.ValueString()) == "" {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid value", name+" must not be empty.")
			return
		}
	}
	repo := config.RepositoryID.ValueString()

	args := git.GetBranchesArgs{
		Project:      converter.String(config.ProjectID.ValueString()),
		RepositoryId: converter.String(repo),
	}
	if !config.BaseVersion.IsNull() {
		versionType := git.GitVersionTypeValues.Branch
		if !config.BaseVersionType.IsNull() {
			versionType = git.GitVersionType(config.BaseVersionType.ValueString())
		}
		args.BaseVersionDescriptor = &git.GitVersionDescriptor{
			Version:     converter.String(config.BaseVersion.ValueString()),
			VersionType: &versionType,
		}
	}
	branches, err := d.client.GitReposClient.GetBranches(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading branches", fmt.Sprintf("Reading the branches of %s: %v", repo, err))
		return
	}

	items := make([]attr.Value, 0)
	if branches != nil {
		for _, branch := range *branches {
			commitID := types.StringNull()
			if branch.Commit != nil && branch.Commit.CommitId != nil {
				commitID = types.StringValue(*branch.Commit.CommitId)
			}
			name := types.StringNull()
			if branch.Name != nil {
				name = types.StringValue(*branch.Name)
			}
			obj, diags := types.ObjectValue(gitRepositoryBranchesItemAttrTypes, map[string]attr.Value{
				"name":            name,
				"commit_id":       commitID,
				"ahead_count":     gitRepositoryBranchesInt64(branch.AheadCount),
				"behind_count":    gitRepositoryBranchesInt64(branch.BehindCount),
				"is_base_version": types.BoolValue(branch.IsBaseVersion != nil && *branch.IsBaseVersion),
			})
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitRepositoryBranchesItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(repo + "/branches")
	state.Branches = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
