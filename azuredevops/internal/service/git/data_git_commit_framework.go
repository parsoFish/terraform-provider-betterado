package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitCommitChangeCountProbe is the smallest change count that makes the service return the per-type
// change counts of a commit; the changes themselves are read by betterado_git_commit_changes.
const gitCommitChangeCountProbe = 1

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitCommitDataSource{}
	_ datasource.DataSourceWithConfigure = &gitCommitDataSource{}
)

// NewGitCommitDataSource returns the framework data source betterado_git_commit.
func NewGitCommitDataSource() datasource.DataSource {
	return &gitCommitDataSource{}
}

type gitCommitDataSource struct {
	client *client.AggregatedClient
}

type gitCommitDataModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	RepositoryID     types.String `tfsdk:"repository_id"`
	CommitID         types.String `tfsdk:"commit_id"`
	Author           types.Object `tfsdk:"author"`
	Committer        types.Object `tfsdk:"committer"`
	Comment          types.String `tfsdk:"comment"`
	CommentTruncated types.Bool   `tfsdk:"comment_truncated"`
	TreeID           types.String `tfsdk:"tree_id"`
	Parents          types.List   `tfsdk:"parents"`
	ChangeCounts     types.Map    `tfsdk:"change_counts"`
	Push             types.Object `tfsdk:"push"`
	WorkItems        types.List   `tfsdk:"work_items"`
	Statuses         types.List   `tfsdk:"statuses"`
	RemoteURL        types.String `tfsdk:"remote_url"`
	URL              types.String `tfsdk:"url"`
}

type gitCommitUserModel struct {
	Name  types.String `tfsdk:"name"`
	Email types.String `tfsdk:"email"`
	Date  types.String `tfsdk:"date"`
}

type gitCommitPushModel struct {
	PushID   types.Int64  `tfsdk:"push_id"`
	Date     types.String `tfsdk:"date"`
	PushedBy types.String `tfsdk:"pushed_by"`
}

type gitCommitWorkItemModel struct {
	ID  types.String `tfsdk:"id"`
	URL types.String `tfsdk:"url"`
}

var (
	gitCommitUserAttrTypes = map[string]attr.Type{
		"name": types.StringType, "email": types.StringType, "date": types.StringType,
	}
	gitCommitPushAttrTypes = map[string]attr.Type{
		"push_id": types.Int64Type, "date": types.StringType, "pushed_by": types.StringType,
	}
	gitCommitWorkItemAttrTypes = map[string]attr.Type{
		"id": types.StringType, "url": types.StringType,
	}
)

func (d *gitCommitDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_commit"
}

func (d *gitCommitDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	userAttrs := func(who string) map[string]schema.Attribute {
		return map[string]schema.Attribute{
			"name":  schema.StringAttribute{Computed: true, Description: "The name of the " + who + "."},
			"email": schema.StringAttribute{Computed: true, Description: "The e-mail address of the " + who + "."},
			"date":  schema.StringAttribute{Computed: true, Description: "When the " + who + " acted, in RFC 3339 format."},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one commit of a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The ID of the data source: `<repository_id>/<commit_id>`."},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project the repository belongs to. Required when `repository_id` is a repository name.",
			},
			"repository_id": schema.StringAttribute{Required: true, Description: "The ID of the Git repository."},
			"commit_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (SHA-1) of the commit.",
				Validators:  gitCommitIDValidators(),
			},
			"author":    schema.SingleNestedAttribute{Computed: true, Description: "The author of the commit.", Attributes: userAttrs("author")},
			"committer": schema.SingleNestedAttribute{Computed: true, Description: "The committer of the commit.", Attributes: userAttrs("committer")},
			"comment":   schema.StringAttribute{Computed: true, Description: "The commit message."},
			"comment_truncated": schema.BoolAttribute{
				Computed:    true,
				Description: "True when `comment` is shorter than the full commit message.",
			},
			"tree_id": schema.StringAttribute{Computed: true, Description: "The ID of the tree the commit points at."},
			"parents": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the parent commits.",
			},
			"change_counts": schema.MapAttribute{
				Computed:    true,
				ElementType: types.Int64Type,
				Description: "The number of changes of each type (`Add`, `Edit`, `Delete`, ...) in the commit.",
			},
			"push": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The push that brought the commit into the repository.",
				Attributes: map[string]schema.Attribute{
					"push_id":   schema.Int64Attribute{Computed: true, Description: "The ID of the push."},
					"date":      schema.StringAttribute{Computed: true, Description: "When the push happened, in RFC 3339 format."},
					"pushed_by": schema.StringAttribute{Computed: true, Description: "The display name of the identity that pushed."},
				},
			},
			"work_items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work items linked to the commit.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":  schema.StringAttribute{Computed: true, Description: "The ID of the work item."},
					"url": schema.StringAttribute{Computed: true, Description: "The REST URL of the work item."},
				}},
			},
			"statuses": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The statuses posted against the commit, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{Attributes: gitCommitStatusAttributes()},
			},
			"remote_url": schema.StringAttribute{Computed: true, Description: "The URL of the commit in the web portal."},
			"url":        schema.StringAttribute{Computed: true, Description: "The REST URL of the commit."},
		},
	}
}

func (d *gitCommitDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := gitCommitDataSourceClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *gitCommitDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitCommitDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := config.ProjectID.ValueString()
	repositoryID := config.RepositoryID.ValueString()
	commitID := config.CommitID.ValueString()

	args := git.GetCommitArgs{
		RepositoryId: converter.String(repositoryID),
		CommitId:     converter.String(commitID),
		ChangeCount:  converter.Int(gitCommitChangeCountProbe),
	}
	if project != "" {
		args.Project = converter.String(project)
	}
	commit, err := d.client.GitReposClient.GetCommit(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Commit not found",
				fmt.Sprintf("Commit %s was not found in repository %s: %v", commitID, repositoryID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading commit",
			fmt.Sprintf("Reading commit %s of repository %s: %v", commitID, repositoryID, err))
		return
	}
	if commit == nil {
		resp.Diagnostics.AddError("Error reading commit", "The service returned no commit.")
		return
	}

	statuses, err := gitCommitListStatuses(ctx, d.client.GitReposClient, project, repositoryID, commitID, false)
	if err != nil {
		resp.Diagnostics.AddError("Error reading commit statuses",
			fmt.Sprintf("Reading statuses of commit %s of repository %s: %v", commitID, repositoryID, err))
		return
	}

	state, diags := gitCommitFlattenDataModel(ctx, config, commit, statuses)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func gitCommitFlattenUser(ctx context.Context, u *git.GitUserDate) (types.Object, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: gitCommitUserAttrTypes}
	if u == nil {
		return types.ObjectNull(gitCommitUserAttrTypes), nil
	}
	return types.ObjectValueFrom(ctx, objType.AttrTypes, gitCommitUserModel{
		Name:  types.StringPointerValue(u.Name),
		Email: types.StringPointerValue(u.Email),
		Date:  gitCommitTimeString(u.Date),
	})
}

func gitCommitFlattenPush(ctx context.Context, p *git.GitPushRef) (types.Object, diag.Diagnostics) {
	if p == nil {
		return types.ObjectNull(gitCommitPushAttrTypes), nil
	}
	m := gitCommitPushModel{PushID: types.Int64Null(), Date: gitCommitTimeString(p.Date), PushedBy: types.StringNull()}
	if p.PushId != nil {
		m.PushID = types.Int64Value(int64(*p.PushId))
	}
	if p.PushedBy != nil {
		m.PushedBy = types.StringPointerValue(p.PushedBy.DisplayName)
	}
	return types.ObjectValueFrom(ctx, gitCommitPushAttrTypes, m)
}

// gitCommitFlattenDataModel builds the data source state from the commit and its statuses.
func gitCommitFlattenDataModel(ctx context.Context, config gitCommitDataModel, commit *git.GitCommit, statuses []git.GitStatus) (gitCommitDataModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	state := gitCommitDataModel{
		ID:           types.StringValue(config.RepositoryID.ValueString() + "/" + config.CommitID.ValueString()),
		ProjectID:    config.ProjectID,
		RepositoryID: config.RepositoryID,
		CommitID:     config.CommitID,
		Comment:      types.StringPointerValue(commit.Comment),
		// The service leaves the flag out when the comment is complete.
		CommentTruncated: types.BoolValue(commit.CommentTruncated != nil && *commit.CommentTruncated),
		TreeID:           types.StringPointerValue(commit.TreeId),
		RemoteURL:        types.StringPointerValue(commit.RemoteUrl),
		URL:              types.StringPointerValue(commit.Url),
	}
	var d diag.Diagnostics
	state.Author, d = gitCommitFlattenUser(ctx, commit.Author)
	diags.Append(d...)
	state.Committer, d = gitCommitFlattenUser(ctx, commit.Committer)
	diags.Append(d...)
	state.Push, d = gitCommitFlattenPush(ctx, commit.Push)
	diags.Append(d...)

	parents := []string{}
	if commit.Parents != nil {
		parents = *commit.Parents
	}
	state.Parents, d = types.ListValueFrom(ctx, types.StringType, parents)
	diags.Append(d...)

	counts := map[string]int64{}
	if commit.ChangeCounts != nil {
		for k, v := range *commit.ChangeCounts {
			counts[k] = int64(v)
		}
	}
	state.ChangeCounts, d = types.MapValueFrom(ctx, types.Int64Type, counts)
	diags.Append(d...)

	workItems := []gitCommitWorkItemModel{}
	if commit.WorkItems != nil {
		for _, w := range *commit.WorkItems {
			workItems = append(workItems, gitCommitWorkItemModel{ID: types.StringPointerValue(w.Id), URL: types.StringPointerValue(w.Url)})
		}
	}
	state.WorkItems, d = types.ListValueFrom(ctx, types.ObjectType{AttrTypes: gitCommitWorkItemAttrTypes}, workItems)
	diags.Append(d...)

	state.Statuses, d = gitCommitFlattenStatuses(ctx, statuses)
	diags.Append(d...)
	return state, diags
}
