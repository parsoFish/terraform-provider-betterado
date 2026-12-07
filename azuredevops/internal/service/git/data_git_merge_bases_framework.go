package git

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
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
	_ datasource.DataSource              = &gitMergeBasesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitMergeBasesDataSource{}
)

// gitMergeBasesCommitIDPattern is a full lowercase or uppercase SHA-1 commit id.
var gitMergeBasesCommitIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// NewGitMergeBasesDataSource returns the betterado_git_merge_bases data source.
func NewGitMergeBasesDataSource() datasource.DataSource {
	return &gitMergeBasesDataSource{}
}

type gitMergeBasesDataSource struct {
	client *client.AggregatedClient
}

type gitMergeBasesModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	RepositoryID       types.String `tfsdk:"repository_id"`
	CommitID           types.String `tfsdk:"commit_id"`
	OtherCommitID      types.String `tfsdk:"other_commit_id"`
	OtherRepositoryID  types.String `tfsdk:"other_repository_id"`
	MergeBaseCommitIDs types.List   `tfsdk:"merge_base_commit_ids"`
	MergeBaseCommitID  types.String `tfsdk:"merge_base_commit_id"`
}

func (d *gitMergeBasesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_merge_bases"
}

func (d *gitMergeBasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	commitID := stringvalidator.RegexMatches(gitMergeBasesCommitIDPattern, "must be a full 40 character commit id")
	resp.Schema = schema.Schema{
		Description: "Reads the merge base commits of two commits: the nearest common ancestors, for example the commit a " +
			"branch should be created from.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "`<repository_id>/<commit_id>/<other_commit_id>`."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the repository.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository that holds `commit_id`.",
			},
			"commit_id": schema.StringAttribute{
				Required:    true,
				Description: "The first commit, usually the tip of the target branch of a merge (40 character SHA-1).",
				Validators:  []validator.String{commitID},
			},
			"other_commit_id": schema.StringAttribute{
				Required:    true,
				Description: "The other commit, usually the tip of the source branch of a merge (40 character SHA-1).",
				Validators:  []validator.String{commitID},
			},
			"other_repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the repository that holds `other_commit_id`, when it is not `repository_id` (for example a fork).",
				Validators:  []validator.String{gitMergeBasesUUIDValidator{}},
			},
			"merge_base_commit_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The ids of the merge base commits. Empty when the two commits share no history.",
			},
			"merge_base_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The first merge base commit id. Null when there is none.",
			},
		},
	}
}

// gitMergeBasesUUIDValidator rejects an other_repository_id that is not a GUID.
type gitMergeBasesUUIDValidator struct{}

func (gitMergeBasesUUIDValidator) Description(_ context.Context) string {
	return "value must be a GUID"
}

func (v gitMergeBasesUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitMergeBasesUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid repository ID",
			fmt.Sprintf("other_repository_id must be the ID (a GUID) of a repository, got %q.", req.ConfigValue.ValueString()))
	}
}

func (d *gitMergeBasesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *gitMergeBasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitMergeBasesModel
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

	args := git.GetMergeBasesArgs{
		Project:            converter.String(config.ProjectID.ValueString()),
		RepositoryNameOrId: converter.String(config.RepositoryID.ValueString()),
		CommitId:           converter.String(config.CommitID.ValueString()),
		OtherCommitId:      converter.String(config.OtherCommitID.ValueString()),
	}
	if !config.OtherRepositoryID.IsNull() {
		other, err := uuid.Parse(config.OtherRepositoryID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("other_repository_id"), "Invalid repository ID", err.Error())
			return
		}
		args.OtherRepositoryId = &other
	}
	bases, err := d.client.GitReposClient.GetMergeBases(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading merge bases",
			fmt.Sprintf("Reading the merge bases of %s and %s in %s: %v", config.CommitID.ValueString(), config.OtherCommitID.ValueString(), config.RepositoryID.ValueString(), err))
		return
	}

	ids := make([]attr.Value, 0)
	if bases != nil {
		for _, c := range *bases {
			if c.CommitId != nil && *c.CommitId != "" {
				ids = append(ids, types.StringValue(*c.CommitId))
			}
		}
	}
	list, diags := types.ListValue(types.StringType, ids)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(fmt.Sprintf("%s/%s/%s", config.RepositoryID.ValueString(), config.CommitID.ValueString(), config.OtherCommitID.ValueString()))
	state.MergeBaseCommitIDs = list
	state.MergeBaseCommitID = types.StringNull()
	if len(ids) > 0 {
		state.MergeBaseCommitID = ids[0].(types.String)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
