package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryBranchDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryBranchDataSource{}
)

// NewGitRepositoryBranchDataSource returns a new framework data source.
func NewGitRepositoryBranchDataSource() datasource.DataSource {
	return &gitRepositoryBranchDataSource{}
}

// gitRepositoryBranchDataSource is the framework implementation of the
// betterado_git_repository_branch data source.
type gitRepositoryBranchDataSource struct {
	client *client.AggregatedClient
}

// gitRepositoryBranchDataModel is the tfsdk model for the data source.
type gitRepositoryBranchDataModel struct {
	ID                  types.String `tfsdk:"id"`
	RepositoryID        types.String `tfsdk:"repository_id"`
	Name                types.String `tfsdk:"name"`
	LastCommitID        types.String `tfsdk:"last_commit_id"`
	LastCommitComment   types.String `tfsdk:"last_commit_comment"`
	LastCommitAuthor    types.Object `tfsdk:"last_commit_author"`
	LastCommitCommitter types.Object `tfsdk:"last_commit_committer"`
	IsLocked            types.Bool   `tfsdk:"is_locked"`
	LockedBy            types.String `tfsdk:"locked_by"`
	Creator             types.String `tfsdk:"creator"`
	Statuses            types.List   `tfsdk:"statuses"`
}

func (d *gitRepositoryBranchDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_branch"
}

func (d *gitRepositoryBranchDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	user := func(what string) schema.SingleNestedAttribute {
		return schema.SingleNestedAttribute{
			Computed:    true,
			Description: what,
			Attributes: map[string]schema.Attribute{
				"name":  schema.StringAttribute{Computed: true, Description: "The name of the user."},
				"email": schema.StringAttribute{Computed: true, Description: "The e-mail address of the user."},
				"date":  schema.StringAttribute{Computed: true, Description: "The date and time of the operation (RFC 3339)."},
			},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one branch of a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the branch, `<repository_id>:<name>`, the form the resource imports.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Git repository.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the branch (short format, without refs/heads/ prefix).",
				Validators:  []validator.String{gitBranchShortName()},
			},
			"last_commit_id":        schema.StringAttribute{Computed: true, Description: "The commit ID of the last commit on this branch."},
			"last_commit_comment":   schema.StringAttribute{Computed: true, Description: "The message of the last commit on this branch."},
			"last_commit_author":    user("The author of the last commit on this branch."),
			"last_commit_committer": user("The committer of the last commit on this branch."),
			"is_locked":             schema.BoolAttribute{Computed: true, Description: "Whether the branch is locked against pushes."},
			"locked_by":             schema.StringAttribute{Computed: true, Description: "The display name of the identity that locked the branch; empty when the branch is not locked."},
			"creator":               schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the branch."},
			"statuses": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The latest commit statuses posted against the tip of the branch.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"context_name":  schema.StringAttribute{Computed: true, Description: "The name of the status context."},
						"context_genre": schema.StringAttribute{Computed: true, Description: "The genre of the status context, typically the tool that posted it."},
						"state":         schema.StringAttribute{Computed: true, Description: "The state of the status (notSet, pending, succeeded, failed, error, notApplicable)."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the status."},
						"target_url":    schema.StringAttribute{Computed: true, Description: "The URL with the details of the status."},
						"created_by":    schema.StringAttribute{Computed: true, Description: "The display name of the identity that posted the status."},
						"creation_date": schema.StringAttribute{Computed: true, Description: "When the status was created (RFC 3339)."},
						"updated_date":  schema.StringAttribute{Computed: true, Description: "When the status was last updated (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *gitRepositoryBranchDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = clients
}

func (d *gitRepositoryBranchDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg gitRepositoryBranchDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := cfg.RepositoryID.ValueString()
	name := cfg.Name.ValueString()
	if strings.HasPrefix(name, REF_BRANCH_PREFIX) {
		resp.Diagnostics.AddError("Invalid branch name",
			fmt.Sprintf("Branch name must be in short format without refs/heads/ prefix, got: %q", name))
		return
	}

	obs, err := gitBranchObserve(ctx, d.client, repoID, name)
	if err != nil {
		if gitBranchIsGone(err, repoID, name) {
			resp.Diagnostics.AddError("Branch not found", fmt.Sprintf("Branch %q does not exist in repository %s.", name, repoID))
			return
		}
		resp.Diagnostics.AddError("Error reading branch", fmt.Sprintf("Reading branch %q: %v", name, err))
		return
	}

	cfg.ID = types.StringValue(fmt.Sprintf("%s:%s", repoID, name))
	cfg.LastCommitID = types.StringValue(obs.CommitID)
	cfg.LastCommitComment = types.StringValue(obs.Comment)
	cfg.LastCommitAuthor = obs.Author
	cfg.LastCommitCommitter = obs.Committer
	cfg.IsLocked = types.BoolValue(obs.IsLocked)
	cfg.LockedBy = types.StringValue(obs.LockedBy)
	cfg.Creator = types.StringValue(obs.Creator)
	cfg.Statuses = obs.Statuses
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
