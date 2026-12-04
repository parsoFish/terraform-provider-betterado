package git

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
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
	_ datasource.DataSource              = &gitRepositoryFileDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryFileDataSource{}
)

// NewGitRepositoryFileDataSource returns a new framework data source.
func NewGitRepositoryFileDataSource() datasource.DataSource {
	return &gitRepositoryFileDataSource{}
}

// gitRepositoryFileDataSource is the framework implementation of betterado_git_repository_file (data source).
type gitRepositoryFileDataSource struct {
	client *client.AggregatedClient
}

// gitRepositoryFileDataModel is the tfsdk model for the data source.
type gitRepositoryFileDataModel struct {
	ID                 types.String `tfsdk:"id"`
	RepositoryID       types.String `tfsdk:"repository_id"`
	File               types.String `tfsdk:"file"`
	Branch             types.String `tfsdk:"branch"`
	Tag                types.String `tfsdk:"tag"`
	CommitID           types.String `tfsdk:"commit_id"`
	Content            types.String `tfsdk:"content"`
	ContentBase64      types.String `tfsdk:"content_base64"`
	LastCommitMessage  types.String `tfsdk:"last_commit_message"`
	AuthorName         types.String `tfsdk:"author_name"`
	AuthorEmail        types.String `tfsdk:"author_email"`
	AuthorDate         types.String `tfsdk:"author_date"`
	CommitterName      types.String `tfsdk:"committer_name"`
	CommitterEmail     types.String `tfsdk:"committer_email"`
	CommitterDate      types.String `tfsdk:"committer_date"`
	ObjectID           types.String `tfsdk:"object_id"`
	OriginalObjectID   types.String `tfsdk:"original_object_id"`
	IsFolder           types.Bool   `tfsdk:"is_folder"`
	IsSymlink          types.Bool   `tfsdk:"is_symlink"`
	GitObjectType      types.String `tfsdk:"git_object_type"`
	ContentMetadata    types.Object `tfsdk:"content_metadata"`
	LastChangeCommitID types.String `tfsdk:"last_change_commit_id"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *gitRepositoryFileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_file"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *gitRepositoryFileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a file from a Git repository in Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The repository ID.",
			},
			"file": schema.StringAttribute{
				Required:    true,
				Description: "The file path.",
			},
			"branch": schema.StringAttribute{
				Optional:    true,
				Description: "The branch name, no default. Exactly one of `branch`, `tag` and `commit_id` must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ExactlyOneOf(path.MatchRoot("tag"), path.MatchRoot("commit_id")),
				},
			},
			"tag": schema.StringAttribute{
				Optional:    true,
				Description: "Optional tag name, no default. Exactly one of `branch`, `tag` and `commit_id` must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"commit_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The commit SHA to read the file at. Set it to pin the read; otherwise it is the SHA of the commit the branch or tag resolved to, for downstream pinning.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"content": schema.StringAttribute{
				Computed:    true,
				Description: "The file's text content. Null for a binary file or a folder; see `content_base64`.",
			},
			"content_base64": schema.StringAttribute{
				Computed:    true,
				Description: "The file's content as standard base64, for any file including binary ones. Null for a folder.",
			},
			"last_commit_message": schema.StringAttribute{
				Computed:    true,
				Description: "The last commit message.",
			},
			"author_name": schema.StringAttribute{
				Computed:    true,
				Description: "The author name of the last commit.",
			},
			"author_email": schema.StringAttribute{
				Computed:    true,
				Description: "The author email of the last commit.",
			},
			"author_date": schema.StringAttribute{
				Computed:    true,
				Description: "The author timestamp of the last commit, RFC 3339.",
			},
			"committer_name": schema.StringAttribute{
				Computed:    true,
				Description: "The committer name of the last commit.",
			},
			"committer_email": schema.StringAttribute{
				Computed:    true,
				Description: "The committer email of the last commit.",
			},
			"committer_date": schema.StringAttribute{
				Computed:    true,
				Description: "The committer timestamp of the last commit, RFC 3339.",
			},
			"object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the item's Git object.",
			},
			"original_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the item's Git object before the change, when the service reports one.",
			},
			"is_folder": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the item is a folder.",
			},
			"is_symlink": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the item is a symbolic link.",
			},
			"git_object_type": schema.StringAttribute{
				Computed:    true,
				Description: "The Git object type of the item, for example `blob`.",
			},
			"content_metadata": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Content type, encoding and binary flags the service reports for the file.",
				Attributes:  gitRepositoryFileDataMetadataAttributes(),
			},
			"last_change_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The SHA of the commit that last changed the item.",
			},
		},
	}
}

func gitRepositoryFileDataMetadataAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"content_type": schema.StringAttribute{Computed: true, Description: "The MIME content type."},
		"encoding":     schema.Int64Attribute{Computed: true, Description: "The text encoding code page."},
		"extension":    schema.StringAttribute{Computed: true, Description: "The file extension."},
		"file_name":    schema.StringAttribute{Computed: true, Description: "The file name."},
		"is_binary":    schema.BoolAttribute{Computed: true, Description: "Whether the service treats the file as binary."},
		"is_image":     schema.BoolAttribute{Computed: true, Description: "Whether the service treats the file as an image."},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *gitRepositoryFileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *gitRepositoryFileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config gitRepositoryFileDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := config.RepositoryID.ValueString()
	file := config.File.ValueString()

	// The schema validates that exactly one of branch, tag and commit_id is set.
	var vDescriptor git.GitVersionDescriptor
	var versionKey, versionValue string
	switch {
	case gitRepositoryFileDataSet(config.Branch):
		versionValue = shortBranchName(config.Branch.ValueString())
		versionKey = "branch"
		vDescriptor = git.GitVersionDescriptor{VersionType: &git.GitVersionTypeValues.Branch, Version: converter.String(versionValue)}
	case gitRepositoryFileDataSet(config.Tag):
		versionValue = shortTagName(config.Tag.ValueString())
		versionKey = "tag"
		vDescriptor = git.GitVersionDescriptor{VersionType: &git.GitVersionTypeValues.Tag, Version: converter.String(versionValue)}
	case gitRepositoryFileDataSet(config.CommitID):
		versionValue = config.CommitID.ValueString()
		versionKey = "commit_id"
		vDescriptor = git.GitVersionDescriptor{VersionType: &git.GitVersionTypeValues.Commit, Version: converter.String(versionValue)}
	default:
		resp.Diagnostics.AddError("Invalid configuration",
			"Exactly one of `branch`, `tag` or `commit_id` must be specified.")
		return
	}

	repoItem, err := d.client.GitReposClient.GetItem(ctx, git.GetItemArgs{
		RepositoryId:           &repoID,
		Path:                   &file,
		IncludeContent:         converter.Bool(true),
		IncludeContentMetadata: converter.Bool(true),
		LatestProcessedChange:  converter.Bool(true),
		VersionDescriptor:      &vDescriptor,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Item not found",
				fmt.Sprintf("Item not found, repositoryID: %s, %s: %s, file: %s. Error: %+v", repoID, versionKey, versionValue, file, err))
			return
		}
		resp.Diagnostics.AddError("Error reading file",
			fmt.Sprintf("Get item failed, repositoryID: %s, %s: %s, file: %s. Error: %+v", repoID, versionKey, versionValue, file, err))
		return
	}

	commit, err := d.client.GitReposClient.GetCommit(ctx, git.GetCommitArgs{
		RepositoryId: &repoID,
		CommitId:     repoItem.CommitId,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading commit",
			fmt.Sprintf("Get commit failed, repositoryID: %s, commitID: %s. Error: %+v", repoID, converter.ToString(repoItem.CommitId, ""), err))
		return
	}

	facts := gitRepositoryFileItemFacts(repoItem)
	commitRef := &git.GitCommitRef{
		Author:    commit.Author,
		Comment:   commit.Comment,
		CommitId:  commit.CommitId,
		Committer: commit.Committer,
	}
	facts = facts.withCommit(commitRef)

	pinned := facts.CommitID
	if gitRepositoryFileDataSet(config.CommitID) {
		pinned = config.CommitID // keep what was configured (it may be an abbreviated SHA)
	}

	state := gitRepositoryFileDataModel{
		ID:                 types.StringValue(fmt.Sprintf("%s/%s:%s:%s", repoID, file, string(*vDescriptor.VersionType), *vDescriptor.Version)),
		RepositoryID:       types.StringValue(repoID),
		File:               types.StringValue(file),
		Branch:             config.Branch,
		Tag:                config.Tag,
		CommitID:           pinned,
		Content:            types.StringNull(),
		ContentBase64:      types.StringNull(),
		LastCommitMessage:  types.StringValue(converter.ToString(commit.Comment, "")),
		AuthorName:         facts.AuthorName,
		AuthorEmail:        facts.AuthorEmail,
		AuthorDate:         facts.AuthorDate,
		CommitterName:      facts.CommitterName,
		CommitterEmail:     facts.CommitterEmail,
		CommitterDate:      facts.CommitterDate,
		ObjectID:           facts.ObjectID,
		OriginalObjectID:   facts.OriginalObjectID,
		IsFolder:           facts.IsFolder,
		IsSymlink:          facts.IsSymlink,
		GitObjectType:      facts.GitObjectType,
		ContentMetadata:    facts.ContentMetadata,
		LastChangeCommitID: facts.LastChangeCommitID,
	}

	if repoItem.IsFolder == nil || !*repoItem.IsFolder {
		raw, err := d.readBytes(ctx, repoID, file, vDescriptor)
		if err != nil {
			resp.Diagnostics.AddError("Error reading file content",
				fmt.Sprintf("Get item content failed, repositoryID: %s, %s: %s, file: %s. Error: %+v", repoID, versionKey, versionValue, file, err))
			return
		}
		state.ContentBase64 = types.StringValue(base64.StdEncoding.EncodeToString(raw))
		if !gitRepositoryFileIsBinary(repoItem) {
			state.Content = types.StringValue(converter.ToString(repoItem.Content, ""))
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func gitRepositoryFileDataSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// readBytes reads the raw bytes of the item at the given version.
func (d *gitRepositoryFileDataSource) readBytes(ctx context.Context, repoID, file string, desc git.GitVersionDescriptor) ([]byte, error) {
	rc, err := d.client.GitReposClient.GetItemContent(ctx, git.GetItemContentArgs{
		RepositoryId:      &repoID,
		Path:              &file,
		VersionDescriptor: &desc,
	})
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, rc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
