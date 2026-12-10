package git

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitRepositoryTagDataSource{}
	_ datasource.DataSourceWithConfigure = &gitRepositoryTagDataSource{}
)

// NewGitRepositoryTagDataSource returns the betterado_git_repository_tag data source.
func NewGitRepositoryTagDataSource() datasource.DataSource {
	return &gitRepositoryTagDataSource{}
}

type gitRepositoryTagDataSource struct {
	client *client.AggregatedClient
}

func (d *gitRepositoryTagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_repository_tag"
}

func (d *gitRepositoryTagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a tag of a Git repository in Azure DevOps, with the commit it resolves to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The data source ID, `<repository_id>:<name>`.",
			},
			"repository_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Git repository.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the tag in short format, without the refs/tags/ prefix.",
			},
			"target_commit_id": schema.StringAttribute{
				Computed:    true,
				Description: "The commit ID the tag points at.",
			},
			"annotated_tag": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The annotated tag object; null for a lightweight tag.",
				Attributes: map[string]schema.Attribute{
					"message": schema.StringAttribute{
						Computed:    true,
						Description: "The tagging message.",
					},
					"tagger_name": schema.StringAttribute{
						Computed:    true,
						Description: "The name of the tagger.",
					},
					"tagger_email": schema.StringAttribute{
						Computed:    true,
						Description: "The email address of the tagger.",
					},
				},
			},
			"object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the tag: the tag object for an annotated tag, the commit for a lightweight tag.",
			},
			"peeled_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The commit ID the tag resolves to.",
			},
			"tagged_date": schema.StringAttribute{
				Computed:    true,
				Description: "The RFC 3339 timestamp an annotated tag was created at; null for a lightweight tag.",
			},
		},
	}
}

func (d *gitRepositoryTagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = clients
}

func (d *gitRepositoryTagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model gitRepositoryTagModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	repoID := model.RepositoryID.ValueString()
	name := model.Name.ValueString()
	if msg := gitTagNameProblem(name); msg != "" {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid tag name", msg)
		return
	}

	snap, err := gitTagLookup(ctx, d.client, repoID, name)
	if err != nil {
		if errors.Is(err, gitTagNotFound) {
			resp.Diagnostics.AddError("Tag not found", fmt.Sprintf("Repository %q has no tag %q", repoID, name))
			return
		}
		resp.Diagnostics.AddError("Error reading tag", fmt.Sprintf("Reading tag %q of repository %q: %v", name, repoID, err))
		return
	}

	model.ID = types.StringValue(gitTagID(repoID, name))
	model.TargetCommitID = types.StringValue(snap.PeeledObjectID)
	model.AnnotatedTag, model.ObjectID, model.PeeledObjectID, model.TaggedDate = gitTagFlattenInto(snap, types.StringNull())
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
