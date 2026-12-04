package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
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

const (
	// gitCommitsDefaultMax is how many commits are read when max_commits is not set.
	gitCommitsDefaultMax = 100
	// gitCommitsHardMax is the largest max_commits accepted.
	gitCommitsHardMax = 10000
	// gitCommitsPageSize is how many commits one request asks for.
	gitCommitsPageSize = 100
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &gitCommitsDataSource{}
	_ datasource.DataSourceWithConfigure        = &gitCommitsDataSource{}
	_ datasource.DataSourceWithConfigValidators = &gitCommitsDataSource{}
)

// NewGitCommitsDataSource returns the betterado_git_commits data source.
func NewGitCommitsDataSource() datasource.DataSource {
	return &gitCommitsDataSource{}
}

type gitCommitsDataSource struct {
	client *client.AggregatedClient
}

type gitCommitsModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	RepositoryID    types.String `tfsdk:"repository_id"`
	Branch          types.String `tfsdk:"branch"`
	Tag             types.String `tfsdk:"tag"`
	CommitID        types.String `tfsdk:"commit_id"`
	CompareBranch   types.String `tfsdk:"compare_branch"`
	CompareTag      types.String `tfsdk:"compare_tag"`
	CompareCommitID types.String `tfsdk:"compare_commit_id"`
	Path            types.String `tfsdk:"path"`
	Author          types.String `tfsdk:"author"`
	Committer       types.String `tfsdk:"committer"`
	FromDate        types.String `tfsdk:"from_date"`
	ToDate          types.String `tfsdk:"to_date"`
	HistoryMode     types.String `tfsdk:"history_mode"`
	ExcludeDeletes  types.Bool   `tfsdk:"exclude_deletes"`
	MaxCommits      types.Int64  `tfsdk:"max_commits"`
	CommitIDs       types.List   `tfsdk:"commit_ids"`
	Commits         types.List   `tfsdk:"commits"`
}

// gitCommitsUserAttrTypes is the shape of the author and committer of a commit.
var gitCommitsUserAttrTypes = map[string]attr.Type{
	"name":  types.StringType,
	"email": types.StringType,
	"date":  types.StringType,
}

// gitCommitsItemAttrTypes is the shape of one entry of commits.
var gitCommitsItemAttrTypes = map[string]attr.Type{
	"commit_id":         types.StringType,
	"comment":           types.StringType,
	"comment_truncated": types.BoolType,
	"author":            types.ObjectType{AttrTypes: gitCommitsUserAttrTypes},
	"committer":         types.ObjectType{AttrTypes: gitCommitsUserAttrTypes},
	"parents":           types.ListType{ElemType: types.StringType},
	"remote_url":        types.StringType,
}

// gitCommitsRFC3339Validator rejects a date that is not RFC 3339.
type gitCommitsRFC3339Validator struct{}

func (gitCommitsRFC3339Validator) Description(_ context.Context) string {
	return "value must be an RFC 3339 date and time"
}

func (v gitCommitsRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitCommitsRFC3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid date",
			fmt.Sprintf("%s must be an RFC 3339 date and time such as 2026-01-31T09:30:00Z, got %q.", req.Path, req.ConfigValue.ValueString()))
	}
}

func (d *gitCommitsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_commits"
}

func (d *gitCommitsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("branch"), path.MatchRoot("tag"), path.MatchRoot("commit_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("compare_branch"), path.MatchRoot("compare_tag"), path.MatchRoot("compare_commit_id")),
	}
}

func (d *gitCommitsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	user := func(what string) schema.SingleNestedAttribute {
		return schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The " + what + " of the commit and when it happened.",
			Attributes: map[string]schema.Attribute{
				"name":  schema.StringAttribute{Computed: true, Description: "The name."},
				"email": schema.StringAttribute{Computed: true, Description: "The e-mail address."},
				"date":  schema.StringAttribute{Computed: true, Description: "When it happened (RFC 3339)."},
			},
		}
	}
	nonEmpty := stringvalidator.LengthAtLeast(1)
	resp.Schema = schema.Schema{
		Description: "Searches the commit history of a repository by branch, tag or commit, path, author, committer and " +
			"date range. Commits come newest first, as `git log` lists them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A hash of the repository and the search."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the repository.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the repository.",
			},
			"branch": schema.StringAttribute{
				Optional:    true,
				Description: "Walk the history of this branch (short name, for example `main`). At most one of `branch`, `tag` and `commit_id`; with none, the default branch.",
				Validators:  []validator.String{nonEmpty},
			},
			"tag": schema.StringAttribute{
				Optional:    true,
				Description: "Walk the history of this tag (short name).",
				Validators:  []validator.String{nonEmpty},
			},
			"commit_id": schema.StringAttribute{
				Optional:    true,
				Description: "Walk the history starting at this commit.",
				Validators:  []validator.String{nonEmpty},
			},
			"compare_branch": schema.StringAttribute{
				Optional:    true,
				Description: "Leave out the commits that are also reachable from this branch (short name). At most one of `compare_branch`, `compare_tag` and `compare_commit_id`; needs `branch`, `tag` or `commit_id`.",
				Validators:  []validator.String{nonEmpty},
			},
			"compare_tag": schema.StringAttribute{
				Optional:    true,
				Description: "Leave out the commits that are also reachable from this tag (short name).",
				Validators:  []validator.String{nonEmpty},
			},
			"compare_commit_id": schema.StringAttribute{
				Optional:    true,
				Description: "Leave out the commits that are also reachable from this commit.",
				Validators:  []validator.String{nonEmpty},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: "Only commits that changed this file or folder (for example `/src/main.go`).",
				Validators:  []validator.String{nonEmpty},
			},
			"author": schema.StringAttribute{
				Optional:    true,
				Description: "Only commits by this author (alias or display name).",
				Validators:  []validator.String{nonEmpty},
			},
			"committer": schema.StringAttribute{
				Optional:    true,
				Description: "Only commits by this committer (alias or display name).",
				Validators:  []validator.String{nonEmpty},
			},
			"from_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only commits made at or after this time (RFC 3339).",
				Validators:  []validator.String{gitCommitsRFC3339Validator{}},
			},
			"to_date": schema.StringAttribute{
				Optional:    true,
				Description: "Only commits made at or before this time (RFC 3339).",
				Validators:  []validator.String{gitCommitsRFC3339Validator{}},
			},
			"history_mode": schema.StringAttribute{
				Optional: true,
				Description: "How history is walked when `path` is set: `simplifiedHistory` (the `git log` default), `firstParent`, " +
					"`fullHistory` or `fullHistorySimplifyMerges`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(git.GitHistoryModeValues.SimplifiedHistory),
					string(git.GitHistoryModeValues.FirstParent),
					string(git.GitHistoryModeValues.FullHistory),
					string(git.GitHistoryModeValues.FullHistorySimplifyMerges),
				)},
			},
			"exclude_deletes": schema.BoolAttribute{
				Optional:    true,
				Description: "With `path`, leave out the commits that deleted it.",
			},
			"max_commits": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most commits to return, 1 to %d. Defaults to %d.", gitCommitsHardMax, gitCommitsDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, gitCommitsHardMax)},
			},
			"commit_ids": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The ids of the commits found, newest first.",
			},
			"commits": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The commits found, newest first.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"commit_id":         schema.StringAttribute{Computed: true, Description: "The commit id (SHA-1)."},
						"comment":           schema.StringAttribute{Computed: true, Description: "The commit message; truncated by the service when long (see `comment_truncated`)."},
						"comment_truncated": schema.BoolAttribute{Computed: true, Description: "Whether `comment` is cut short."},
						"author":            user("author"),
						"committer":         user("committer"),
						"parents": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The ids of the parent commits.",
						},
						"remote_url": schema.StringAttribute{Computed: true, Description: "The web URL of the commit."},
					},
				},
			},
		},
	}
}

func (d *gitCommitsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// gitCommitsVersion is the version descriptor of a branch, tag or commit given in the configuration,
// or nil when none is.
func gitCommitsVersion(branch, tag, commit types.String) *git.GitVersionDescriptor {
	switch {
	case !branch.IsNull():
		return &git.GitVersionDescriptor{Version: converter.String(shortBranchName(branch.ValueString())), VersionType: &git.GitVersionTypeValues.Branch}
	case !tag.IsNull():
		return &git.GitVersionDescriptor{Version: converter.String(shortTagName(tag.ValueString())), VersionType: &git.GitVersionTypeValues.Tag}
	case !commit.IsNull():
		return &git.GitVersionDescriptor{Version: converter.String(commit.ValueString()), VersionType: &git.GitVersionTypeValues.Commit}
	}
	return nil
}

// gitCommitsCriteria is the search the configuration asks for.
func gitCommitsCriteria(m gitCommitsModel) *git.GitQueryCommitsCriteria {
	c := &git.GitQueryCommitsCriteria{
		ItemVersion:    gitCommitsVersion(m.Branch, m.Tag, m.CommitID),
		CompareVersion: gitCommitsVersion(m.CompareBranch, m.CompareTag, m.CompareCommitID),
	}
	setString := func(dst **string, v types.String) {
		if !v.IsNull() {
			*dst = converter.String(v.ValueString())
		}
	}
	setString(&c.ItemPath, m.Path)
	setString(&c.Author, m.Author)
	setString(&c.User, m.Committer)
	setString(&c.FromDate, m.FromDate)
	setString(&c.ToDate, m.ToDate)
	if !m.HistoryMode.IsNull() {
		mode := git.GitHistoryMode(m.HistoryMode.ValueString())
		c.HistoryMode = &mode
	}
	if !m.ExcludeDeletes.IsNull() {
		c.ExcludeDeletes = converter.Bool(m.ExcludeDeletes.ValueBool())
	}
	return c
}

// gitCommitsID names a search: the repository and every criterion that narrows it.
func gitCommitsID(m gitCommitsModel, limit int) string {
	parts := []string{m.ProjectID.ValueString(), m.RepositoryID.ValueString()}
	for _, v := range []types.String{
		m.Branch, m.Tag, m.CommitID, m.CompareBranch, m.CompareTag, m.CompareCommitID, m.Path, m.Author, m.Committer,
		m.FromDate, m.ToDate, m.HistoryMode,
	} {
		parts = append(parts, v.ValueString())
	}
	parts = append(parts, fmt.Sprint(m.ExcludeDeletes.ValueBool()), fmt.Sprint(limit))
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "gitCommits#" + hex.EncodeToString(sum[:16])
}

// gitCommitsFetch reads up to limit commits, a page at a time.
func gitCommitsFetch(ctx context.Context, c *client.AggregatedClient, project, repo string, criteria *git.GitQueryCommitsCriteria, limit int) ([]git.GitCommitRef, error) {
	found := make([]git.GitCommitRef, 0)
	for len(found) < limit {
		top := gitCommitsPageSize
		if left := limit - len(found); left < top {
			top = left
		}
		skip := len(found)
		page := *criteria
		page.Top, page.Skip = &top, &skip
		commits, err := c.GitReposClient.GetCommits(ctx, git.GetCommitsArgs{
			Project:        converter.String(project),
			RepositoryId:   converter.String(repo),
			SearchCriteria: &page,
		})
		if err != nil {
			return nil, err
		}
		if commits == nil || len(*commits) == 0 {
			break
		}
		found = append(found, *commits...)
		if len(*commits) < top {
			break
		}
	}
	if len(found) > limit {
		found = found[:limit]
	}
	return found, nil
}

func gitCommitsUser(u *git.GitUserDate) types.Object {
	if u == nil {
		return types.ObjectNull(gitCommitsUserAttrTypes)
	}
	str := func(s *string) attr.Value {
		if s == nil {
			return types.StringNull()
		}
		return types.StringValue(*s)
	}
	return types.ObjectValueMust(gitCommitsUserAttrTypes, map[string]attr.Value{
		"name":  str(u.Name),
		"email": str(u.Email),
		"date":  gitPullRequestTime(u.Date),
	})
}

func gitCommitsStringList(values *[]string) types.List {
	elems := make([]attr.Value, 0)
	if values != nil {
		for _, v := range *values {
			elems = append(elems, types.StringValue(v))
		}
	}
	return types.ListValueMust(types.StringType, elems)
}

func (d *gitCommitsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitCommitsModel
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
	if config.itemVersionUnset() && !config.compareUnset() {
		resp.Diagnostics.AddError("Invalid configuration", "compare_branch, compare_tag and compare_commit_id need branch, tag or commit_id.")
		return
	}
	limit := gitCommitsDefaultMax
	if !config.MaxCommits.IsNull() {
		limit = int(config.MaxCommits.ValueInt64())
	}

	commits, err := gitCommitsFetch(ctx, d.client, config.ProjectID.ValueString(), config.RepositoryID.ValueString(), gitCommitsCriteria(config), limit)
	if err != nil {
		resp.Diagnostics.AddError("Error reading commits", fmt.Sprintf("Reading the commits of %s: %v", config.RepositoryID.ValueString(), err))
		return
	}

	ids := make([]attr.Value, 0, len(commits))
	items := make([]attr.Value, 0, len(commits))
	for _, c := range commits {
		id := converter.ToString(c.CommitId, "")
		ids = append(ids, types.StringValue(id))
		obj, diags := types.ObjectValue(gitCommitsItemAttrTypes, map[string]attr.Value{
			"commit_id":         types.StringValue(id),
			"comment":           types.StringValue(converter.ToString(c.Comment, "")),
			"comment_truncated": types.BoolValue(converter.ToBool(c.CommentTruncated, false)),
			"author":            gitCommitsUser(c.Author),
			"committer":         gitCommitsUser(c.Committer),
			"parents":           gitCommitsStringList(c.Parents),
			"remote_url":        types.StringValue(converter.ToString(c.RemoteUrl, "")),
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, obj)
	}
	idList, diags := types.ListValue(types.StringType, ids)
	resp.Diagnostics.Append(diags...)
	itemList, diags := types.ListValue(types.ObjectType{AttrTypes: gitCommitsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := config
	state.ID = types.StringValue(gitCommitsID(config, limit))
	state.CommitIDs = idList
	state.Commits = itemList
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// itemVersionUnset reports whether none of branch, tag and commit_id is configured.
func (m gitCommitsModel) itemVersionUnset() bool {
	return m.Branch.IsNull() && m.Tag.IsNull() && m.CommitID.IsNull()
}

// compareUnset reports whether none of the compare_* attributes is configured.
func (m gitCommitsModel) compareUnset() bool {
	return m.CompareBranch.IsNull() && m.CompareTag.IsNull() && m.CompareCommitID.IsNull()
}
