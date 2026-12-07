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

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitPullRequestReviewersDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPullRequestReviewersDataSource{}
)

// NewGitPullRequestReviewersDataSource returns the betterado_git_pull_request_reviewers data source.
func NewGitPullRequestReviewersDataSource() datasource.DataSource {
	return &gitPullRequestReviewersDataSource{}
}

type gitPullRequestReviewersDataSource struct {
	client *client.AggregatedClient
}

type gitPullRequestReviewersModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	RepositoryID  types.String `tfsdk:"repository_id"`
	PullRequestID types.Int64  `tfsdk:"pull_request_id"`
	Reviewers     types.List   `tfsdk:"reviewers"`
}

// gitPullRequestReviewersItemAttrTypes is the shape of one reviewer.
var gitPullRequestReviewersItemAttrTypes = map[string]attr.Type{
	"id":                   types.StringType,
	"display_name":         types.StringType,
	"unique_name":          types.StringType,
	"is_required":          types.BoolType,
	"is_flagged":           types.BoolType,
	"has_declined":         types.BoolType,
	"vote":                 types.Int64Type,
	"voted_for":            types.ListType{ElemType: types.ObjectType{AttrTypes: gitPullRequestReviewerVotedForAttrTypes}},
	"is_deleted_in_origin": types.BoolType,
}

func (d *gitPullRequestReviewersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_reviewers"
}

func (d *gitPullRequestReviewersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the reviewers of a pull request with their votes: the reviewers added by hand, by a branch " +
			"policy or as members of a group that was added.",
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
			"reviewers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The reviewers of the pull request.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":           schema.StringAttribute{Computed: true, Description: "The ID of the reviewer identity."},
						"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the reviewer."},
						"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the reviewer."},
						"is_required":  schema.BoolAttribute{Computed: true, Description: "Whether the reviewer's approval is required."},
						"is_flagged":   schema.BoolAttribute{Computed: true, Description: "Whether the reviewer is flagged for attention."},
						"has_declined": schema.BoolAttribute{Computed: true, Description: "Whether the reviewer has declined to review."},
						"vote": schema.Int64Attribute{
							Computed:    true,
							Description: "The reviewer's vote: 10 approved, 5 approved with suggestions, 0 no vote, -5 waiting for the author, -10 rejected.",
						},
						"voted_for": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The groups or teams the reviewer voted for, with the vote cast for each.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":           schema.StringAttribute{Computed: true, Description: "The ID of the group."},
									"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the group."},
									"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name of the group."},
									"vote":         schema.Int64Attribute{Computed: true, Description: "The vote cast for the group."},
								},
							},
						},
						"is_deleted_in_origin": schema.BoolAttribute{Computed: true, Description: "Whether the reviewer identity was deleted in the identity provider."},
					},
				},
			},
		},
	}
}

func (d *gitPullRequestReviewersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// gitPullRequestReviewersVotedFor maps the groups a reviewer voted for.
func gitPullRequestReviewersVotedFor(votedFor *[]git.IdentityRefWithVote) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: gitPullRequestReviewerVotedForAttrTypes}
	groups := make([]attr.Value, 0)
	if votedFor != nil {
		for _, group := range *votedFor {
			vote := int64(0)
			if group.Vote != nil {
				vote = int64(*group.Vote)
			}
			obj, diags := types.ObjectValue(gitPullRequestReviewerVotedForAttrTypes, map[string]attr.Value{
				"id":           types.StringValue(gitPullRequestReviewerString(group.Id)),
				"display_name": types.StringValue(gitPullRequestReviewerString(group.DisplayName)),
				"unique_name":  types.StringValue(gitPullRequestReviewerString(group.UniqueName)),
				"vote":         types.Int64Value(vote),
			})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			groups = append(groups, obj)
		}
	}
	return types.ListValue(elemType, groups)
}

func (d *gitPullRequestReviewersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitPullRequestReviewersModel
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
	prID := int(config.PullRequestID.ValueInt64())

	reviewers, err := d.client.GitReposClient.GetPullRequestReviewers(ctx, git.GetPullRequestReviewersArgs{
		Project:       converter.String(config.ProjectID.ValueString()),
		RepositoryId:  converter.String(repo),
		PullRequestId: converter.Int(prID),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request reviewers", fmt.Sprintf("Reading the reviewers of pull request %d in %s: %v", prID, repo, err))
		return
	}

	items := make([]attr.Value, 0)
	if reviewers != nil {
		for i := range *reviewers {
			rv := (*reviewers)[i]
			flags := gitPullRequestReviewerFlagsOf(&rv)
			vote := int64(0)
			if rv.Vote != nil {
				vote = int64(*rv.Vote)
			}
			votedFor, diags := gitPullRequestReviewersVotedFor(rv.VotedFor)
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			obj, diags := types.ObjectValue(gitPullRequestReviewersItemAttrTypes, map[string]attr.Value{
				"id":                   types.StringValue(gitPullRequestReviewerString(rv.Id)),
				"display_name":         types.StringValue(gitPullRequestReviewerString(rv.DisplayName)),
				"unique_name":          types.StringValue(gitPullRequestReviewerString(rv.UniqueName)),
				"is_required":          types.BoolValue(flags.isRequired),
				"is_flagged":           types.BoolValue(flags.isFlagged),
				"has_declined":         types.BoolValue(flags.hasDeclined),
				"vote":                 types.Int64Value(vote),
				"voted_for":            votedFor,
				"is_deleted_in_origin": types.BoolValue(converter.ToBool(rv.IsDeletedInOrigin, false)),
			})
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPullRequestReviewersItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(fmt.Sprintf("%s/%d", repo, prID))
	state.Reviewers = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
