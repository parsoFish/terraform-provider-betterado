package git

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitRepositoryBlobSHA1 is a git object ID: 40 hexadecimal digits.
var gitRepositoryBlobSHA1 = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryBlobDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryBlobDataSource{}
)

// NewGitRepositoryBlobDataSource returns the betterado_git_repository_blob data source.
func NewGitRepositoryBlobDataSource() datasource.DataSource {
	return &gitRepositoryBlobDataSource{}
}

type gitRepositoryBlobDataSource struct {
	client *client.AggregatedClient
}

type gitRepositoryBlobModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	RepositoryID types.String `tfsdk:"repository_id"`
	SHA1         types.String `tfsdk:"sha1"`
	ObjectID     types.String `tfsdk:"object_id"`
	Size         types.Int64  `tfsdk:"size"`
}

func (d *gitRepositoryBlobDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_blob"
}

func (d *gitRepositoryBlobDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Reads the metadata (object ID and size) of one blob of a Git repository, by its SHA-1.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<repository_id>/<sha1>`.",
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
			"sha1": schema.StringAttribute{
				Required:    true,
				Description: "The SHA-1 of the blob: 40 hexadecimal digits, as git computes it over the file.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(gitRepositoryBlobSHA1, "must be a SHA-1: 40 hexadecimal digits"),
				},
			},
			"object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID the service reports for the blob.",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "The size of the blob content, in bytes.",
			},
		},
	}
}

func (d *gitRepositoryBlobDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *gitRepositoryBlobDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitRepositoryBlobModel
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
	if !gitRepositoryBlobSHA1.MatchString(config.SHA1.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("sha1"), "Invalid value", "sha1 must be a SHA-1: 40 hexadecimal digits.")
		return
	}
	repo, sha := config.RepositoryID.ValueString(), strings.ToLower(config.SHA1.ValueString())

	blob, err := d.client.GitReposClient.GetBlob(ctx, git.GetBlobArgs{
		Project:      converter.String(config.ProjectID.ValueString()),
		RepositoryId: converter.String(repo),
		Sha1:         converter.String(sha),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading blob", fmt.Sprintf("Reading blob %s of %s: %v", sha, repo, err))
		return
	}
	if blob == nil || blob.ObjectId == nil {
		resp.Diagnostics.AddError("Error reading blob", fmt.Sprintf("The service returned no blob %s of %s.", sha, repo))
		return
	}

	state := config
	state.ID = types.StringValue(repo + "/" + sha)
	state.ObjectID = types.StringValue(*blob.ObjectId)
	state.Size = types.Int64Null()
	if blob.Size != nil {
		state.Size = types.Int64Value(int64(*blob.Size))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
