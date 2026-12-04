package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// gitPullRequestIterationsCommitsPage is how many commits one request for the commits of an iteration asks for
	// (the service's own maximum).
	gitPullRequestIterationsCommitsPage = 500
	// gitPullRequestIterationsChangesPage is how many changes one request for the changes of an iteration asks for.
	gitPullRequestIterationsChangesPage = 2000
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitPullRequestIterationsDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPullRequestIterationsDataSource{}
)

// NewGitPullRequestIterationsDataSource returns the betterado_git_pull_request_iterations data source.
func NewGitPullRequestIterationsDataSource() datasource.DataSource {
	return &gitPullRequestIterationsDataSource{}
}

type gitPullRequestIterationsDataSource struct {
	client *client.AggregatedClient
}

type gitPullRequestIterationsModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	RepositoryID   types.String `tfsdk:"repository_id"`
	PullRequestID  types.Int64  `tfsdk:"pull_request_id"`
	IncludeCommits types.Bool   `tfsdk:"include_commits"`
	IncludeChanges types.Bool   `tfsdk:"include_changes"`
	Iterations     types.List   `tfsdk:"iterations"`
}

// gitPullRequestIterationsChangeAttrTypes is the shape of one change of an iteration.
var gitPullRequestIterationsChangeAttrTypes = map[string]attr.Type{
	"change_id":     types.Int64Type,
	"change_type":   types.StringType,
	"path":          types.StringType,
	"original_path": types.StringType,
}

// gitPullRequestIterationsItemAttrTypes is the shape of one iteration.
var gitPullRequestIterationsItemAttrTypes = map[string]attr.Type{
	"id":                        types.Int64Type,
	"author":                    types.ObjectType{AttrTypes: gitPullRequestIdentityAttrTypes},
	"created_date":              types.StringType,
	"updated_date":              types.StringType,
	"description":               types.StringType,
	"reason":                    types.StringType,
	"source_commit_id":          types.StringType,
	"target_commit_id":          types.StringType,
	"common_ancestor_commit_id": types.StringType,
	"push_id":                   types.Int64Type,
	"has_more_commits":          types.BoolType,
	"old_target_ref_name":       types.StringType,
	"new_target_ref_name":       types.StringType,
	"commit_ids":                types.ListType{ElemType: types.StringType},
	"changes":                   types.ListType{ElemType: types.ObjectType{AttrTypes: gitPullRequestIterationsChangeAttrTypes}},
}

func (d *gitPullRequestIterationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_iterations"
}

func (d *gitPullRequestIterationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the iterations of a pull request: the first state of the source branch and every later push " +
			"to it, with who made it, the commits it covers and, on request, the commits and file changes of each.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "`<repository_id>/<pull_request_id>`."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the repository.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository of the pull request's target branch.",
			},
			"pull_request_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the pull request.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"include_commits": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the commits of every iteration into `commit_ids` (one request per iteration). Defaults to false.",
			},
			"include_changes": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the file changes of every iteration into `changes` (one request per iteration), compared with the common ancestor of the source and target branches. Defaults to false.",
			},
			"iterations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The iterations, oldest first.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{Computed: true, Description: "The ID of the iteration, 1 for the first."},
						"author": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that created the iteration.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"created_date":              schema.StringAttribute{Computed: true, Description: "When the iteration was created (RFC 3339)."},
						"updated_date":              schema.StringAttribute{Computed: true, Description: "When the iteration was last updated (RFC 3339)."},
						"description":               schema.StringAttribute{Computed: true, Description: "The description of the iteration."},
						"reason":                    schema.StringAttribute{Computed: true, Description: "Why the iteration was created: `create`, `push`, `forcePush`, `rebase`, `retarget`, `resolveConflicts` or `unknown`."},
						"source_commit_id":          schema.StringAttribute{Computed: true, Description: "The head commit of the source branch in this iteration."},
						"target_commit_id":          schema.StringAttribute{Computed: true, Description: "The head commit of the target branch in this iteration."},
						"common_ancestor_commit_id": schema.StringAttribute{Computed: true, Description: "The first common commit of the source and target branches."},
						"push_id":                   schema.Int64Attribute{Computed: true, Description: "The ID of the push that created the iteration."},
						"has_more_commits":          schema.BoolAttribute{Computed: true, Description: "Whether the service left commits out of the iteration."},
						"old_target_ref_name":       schema.StringAttribute{Computed: true, Description: "For a `retarget` iteration, the target branch it had before."},
						"new_target_ref_name":       schema.StringAttribute{Computed: true, Description: "For a `retarget` iteration, the target branch it has now."},
						"commit_ids": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The ids of the commits of the iteration. Null unless `include_commits` is true.",
						},
						"changes": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The file changes of the iteration. Null unless `include_changes` is true.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"change_id":     schema.Int64Attribute{Computed: true, Description: "The ID of the change within the iteration."},
									"change_type":   schema.StringAttribute{Computed: true, Description: "The kind of change: `add`, `edit`, `delete`, `rename` and so on."},
									"path":          schema.StringAttribute{Computed: true, Description: "The path of the changed item."},
									"original_path": schema.StringAttribute{Computed: true, Description: "The path the item had before, when it was renamed. Null otherwise."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *gitPullRequestIterationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// gitPullRequestIterationsCommitIDs reads every commit of one iteration, a page at a time.
func gitPullRequestIterationsCommitIDs(ctx context.Context, c *client.AggregatedClient, project, repo string, pullRequestID, iterationID int) ([]attr.Value, error) {
	ids := make([]attr.Value, 0)
	for {
		skip := len(ids)
		top := gitPullRequestIterationsCommitsPage
		page, err := c.GitReposClient.GetPullRequestIterationCommits(ctx, git.GetPullRequestIterationCommitsArgs{
			Project:       converter.String(project),
			RepositoryId:  converter.String(repo),
			PullRequestId: converter.Int(pullRequestID),
			IterationId:   converter.Int(iterationID),
			Top:           &top,
			Skip:          &skip,
		})
		if err != nil {
			return nil, err
		}
		if page == nil || len(*page) == 0 {
			return ids, nil
		}
		for _, commit := range *page {
			ids = append(ids, types.StringValue(converter.ToString(commit.CommitId, "")))
		}
		if len(*page) < top {
			return ids, nil
		}
	}
}

// gitPullRequestIterationsChanges reads every file change of one iteration, a page at a time.
func gitPullRequestIterationsChanges(ctx context.Context, c *client.AggregatedClient, project, repo string, pullRequestID, iterationID int) ([]attr.Value, error) {
	changes := make([]attr.Value, 0)
	for {
		skip := len(changes)
		top := gitPullRequestIterationsChangesPage
		page, err := c.GitReposClient.GetPullRequestIterationChanges(ctx, git.GetPullRequestIterationChangesArgs{
			Project:       converter.String(project),
			RepositoryId:  converter.String(repo),
			PullRequestId: converter.Int(pullRequestID),
			IterationId:   converter.Int(iterationID),
			Top:           &top,
			Skip:          &skip,
		})
		if err != nil {
			return nil, err
		}
		if page == nil || page.ChangeEntries == nil || len(*page.ChangeEntries) == 0 {
			return changes, nil
		}
		for _, change := range *page.ChangeEntries {
			changes = append(changes, gitPullRequestIterationsChange(change))
		}
		if len(*page.ChangeEntries) < top && (page.NextSkip == nil || *page.NextSkip == 0) {
			return changes, nil
		}
	}
}

// gitPullRequestIterationsChange maps one change; the changed item's path is inside the free-form item.
func gitPullRequestIterationsChange(change git.GitPullRequestChange) attr.Value {
	itemPath := types.StringNull()
	if item, ok := change.Item.(map[string]interface{}); ok {
		if p, ok := item["path"].(string); ok {
			itemPath = types.StringValue(p)
		}
	}
	changeType := types.StringNull()
	if change.ChangeType != nil {
		changeType = types.StringValue(string(*change.ChangeType))
	}
	changeID := types.Int64Null()
	if change.ChangeId != nil {
		changeID = types.Int64Value(int64(*change.ChangeId))
	}
	originalPath := types.StringNull()
	if change.OriginalPath != nil {
		originalPath = types.StringValue(*change.OriginalPath)
	}
	return types.ObjectValueMust(gitPullRequestIterationsChangeAttrTypes, map[string]attr.Value{
		"change_id":     changeID,
		"change_type":   changeType,
		"path":          itemPath,
		"original_path": originalPath,
	})
}

func gitPullRequestIterationsCommitID(c *git.GitCommitRef) types.String {
	if c == nil || c.CommitId == nil {
		return types.StringNull()
	}
	return types.StringValue(*c.CommitId)
}

func gitPullRequestIterationsOptionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

func (d *gitPullRequestIterationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitPullRequestIterationsModel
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
	project, repo := config.ProjectID.ValueString(), config.RepositoryID.ValueString()
	prID := int(config.PullRequestID.ValueInt64())

	iterations, err := d.client.GitReposClient.GetPullRequestIterations(ctx, git.GetPullRequestIterationsArgs{
		Project:       converter.String(project),
		RepositoryId:  converter.String(repo),
		PullRequestId: converter.Int(prID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request iterations", fmt.Sprintf("Reading the iterations of pull request %d in %s: %v", prID, repo, err))
		return
	}

	items := make([]attr.Value, 0)
	if iterations != nil {
		for _, it := range *iterations {
			if it.Id == nil {
				continue
			}
			item, diags := d.iterationObject(ctx, project, repo, prID, it, config.IncludeCommits.ValueBool(), config.IncludeChanges.ValueBool())
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, item)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPullRequestIterationsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(fmt.Sprintf("%s/%d", repo, prID))
	state.Iterations = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// iterationObject maps one iteration, reading its commits and changes when they are asked for.
func (d *gitPullRequestIterationsDataSource) iterationObject(
	ctx context.Context, project, repo string, prID int, it git.GitPullRequestIteration, withCommits, withChanges bool,
) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	commitIDs := types.ListNull(types.StringType)
	if withCommits {
		ids, err := gitPullRequestIterationsCommitIDs(ctx, d.client, project, repo, prID, *it.Id)
		if err != nil {
			diags.AddError("Error reading pull request iteration commits", fmt.Sprintf("Reading the commits of iteration %d of pull request %d: %v", *it.Id, prID, err))
			return nil, diags
		}
		commitIDs = types.ListValueMust(types.StringType, ids)
	}
	changes := types.ListNull(types.ObjectType{AttrTypes: gitPullRequestIterationsChangeAttrTypes})
	if withChanges {
		entries, err := gitPullRequestIterationsChanges(ctx, d.client, project, repo, prID, *it.Id)
		if err != nil {
			diags.AddError("Error reading pull request iteration changes", fmt.Sprintf("Reading the changes of iteration %d of pull request %d: %v", *it.Id, prID, err))
			return nil, diags
		}
		changes = types.ListValueMust(types.ObjectType{AttrTypes: gitPullRequestIterationsChangeAttrTypes}, entries)
	}
	pushID := types.Int64Null()
	if it.Push != nil && it.Push.PushId != nil {
		pushID = types.Int64Value(int64(*it.Push.PushId))
	}
	reason := types.StringNull()
	if it.Reason != nil {
		reason = types.StringValue(string(*it.Reason))
	}
	obj, objDiags := types.ObjectValue(gitPullRequestIterationsItemAttrTypes, map[string]attr.Value{
		"id":                        types.Int64Value(int64(*it.Id)),
		"author":                    gitPullRequestIdentity(it.Author),
		"created_date":              gitPullRequestTime(it.CreatedDate),
		"updated_date":              gitPullRequestTime(it.UpdatedDate),
		"description":               gitPullRequestIterationsOptionalString(it.Description),
		"reason":                    reason,
		"source_commit_id":          gitPullRequestIterationsCommitID(it.SourceRefCommit),
		"target_commit_id":          gitPullRequestIterationsCommitID(it.TargetRefCommit),
		"common_ancestor_commit_id": gitPullRequestIterationsCommitID(it.CommonRefCommit),
		"push_id":                   pushID,
		"has_more_commits":          types.BoolValue(converter.ToBool(it.HasMoreCommits, false)),
		"old_target_ref_name":       gitPullRequestIterationsOptionalString(it.OldTargetRefName),
		"new_target_ref_name":       gitPullRequestIterationsOptionalString(it.NewTargetRefName),
		"commit_ids":                commitIDs,
		"changes":                   changes,
	})
	diags.Append(objDiags...)
	return obj, diags
}
