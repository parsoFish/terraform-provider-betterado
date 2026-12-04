package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	// gitPullRequestsDefaultMax is how many pull requests are read when max_results is not set.
	gitPullRequestsDefaultMax = 100
	// gitPullRequestsMaxResults is the most max_results may ask for.
	gitPullRequestsMaxResults = 5000
	// gitPullRequestsPageSize is how many pull requests one request asks the service for.
	gitPullRequestsPageSize = 100
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitPullRequestsDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPullRequestsDataSource{}
)

// NewGitPullRequestsDataSource returns the betterado_git_pull_requests data source.
func NewGitPullRequestsDataSource() datasource.DataSource {
	return &gitPullRequestsDataSource{}
}

type gitPullRequestsDataSource struct {
	client *client.AggregatedClient
}

type gitPullRequestsModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	RepositoryID       types.String `tfsdk:"repository_id"`
	Status             types.String `tfsdk:"status"`
	CreatorID          types.String `tfsdk:"creator_id"`
	ReviewerID         types.String `tfsdk:"reviewer_id"`
	SourceBranch       types.String `tfsdk:"source_branch"`
	TargetBranch       types.String `tfsdk:"target_branch"`
	SourceRepositoryID types.String `tfsdk:"source_repository_id"`
	MaxResults         types.Int64  `tfsdk:"max_results"`
	PullRequests       types.List   `tfsdk:"pull_requests"`
}

// gitPullRequestsItemAttrTypes is the shape of one pull request.
var gitPullRequestsItemAttrTypes = map[string]attr.Type{
	"pull_request_id":      types.Int64Type,
	"title":                types.StringType,
	"description":          types.StringType,
	"status":               types.StringType,
	"is_draft":             types.BoolType,
	"source_branch":        types.StringType,
	"target_branch":        types.StringType,
	"repository_id":        types.StringType,
	"merge_status":         types.StringType,
	"artifact_id":          types.StringType,
	"last_merge_commit_id": types.StringType,
	"created_by":           types.ObjectType{AttrTypes: gitPullRequestIdentityAttrTypes},
	"creation_date":        types.StringType,
	"closed_date":          types.StringType,
}

func (d *gitPullRequestsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_requests"
}

func (d *gitPullRequestsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Searches the pull requests of a project, or of one of its repositories, by status, creator, reviewer " +
			"or branch.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A hash of the search: the project, the repository and the criteria.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  nonEmpty,
			},
			"repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests whose target branch is in this repository (ID or name).",
				Validators:  nonEmpty,
			},
			"status": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests in this state: `active`, `abandoned`, `completed` or `all`. The service lists the active ones when it is not set.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(git.PullRequestStatusValues.Active),
					string(git.PullRequestStatusValues.Abandoned),
					string(git.PullRequestStatusValues.Completed),
					string(git.PullRequestStatusValues.All),
				)},
			},
			"creator_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests created by this identity (its ID, a GUID).",
				Validators:  nonEmpty,
			},
			"reviewer_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests that have this identity as a reviewer (its ID, a GUID).",
				Validators:  nonEmpty,
			},
			"source_branch": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests from this branch, as a full ref name such as `refs/heads/feature`.",
				Validators:  nonEmpty,
			},
			"target_branch": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests into this branch, as a full ref name such as `refs/heads/main`.",
				Validators:  nonEmpty,
			},
			"source_repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only the pull requests whose source branch is in this repository (its ID, a GUID).",
				Validators:  nonEmpty,
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most pull requests to read. Defaults to %d.", gitPullRequestsDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, gitPullRequestsMaxResults)},
			},
			"pull_requests": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The pull requests that match, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"pull_request_id":      schema.Int64Attribute{Computed: true, Description: "The ID of the pull request."},
						"title":                schema.StringAttribute{Computed: true, Description: "The title."},
						"description":          schema.StringAttribute{Computed: true, Description: "The description; null when it has none."},
						"status":               schema.StringAttribute{Computed: true, Description: "The status: `active`, `abandoned` or `completed`."},
						"is_draft":             schema.BoolAttribute{Computed: true, Description: "Whether the pull request is a draft."},
						"source_branch":        schema.StringAttribute{Computed: true, Description: "The source branch, as a full ref name."},
						"target_branch":        schema.StringAttribute{Computed: true, Description: "The target branch, as a full ref name."},
						"repository_id":        schema.StringAttribute{Computed: true, Description: "The ID of the repository of the target branch."},
						"merge_status":         schema.StringAttribute{Computed: true, Description: "The status of the merge of the branches, for example `succeeded` or `conflicts`."},
						"artifact_id":          schema.StringAttribute{Computed: true, Description: "The artifact ID of the pull request."},
						"last_merge_commit_id": schema.StringAttribute{Computed: true, Description: "The ID of the last merge commit; null when there is none."},
						"created_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that created the pull request.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"creation_date": schema.StringAttribute{Computed: true, Description: "When the pull request was created (RFC 3339)."},
						"closed_date":   schema.StringAttribute{Computed: true, Description: "When the pull request was closed (RFC 3339); null while it is open."},
					},
				},
			},
		},
	}
}

func (d *gitPullRequestsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// gitPullRequestsGUID reads an optional attribute that must be a GUID.
func gitPullRequestsGUID(name string, v types.String, diags *diag.Diagnostics) *uuid.UUID {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(v.ValueString()))
	if err != nil {
		diags.AddAttributeError(path.Root(name), "Invalid value", fmt.Sprintf("%s must be a GUID, got %q.", name, v.ValueString()))
		return nil
	}
	return &id
}

// gitPullRequestsCriteria is the search the configuration asks for.
func gitPullRequestsCriteria(config gitPullRequestsModel, diags *diag.Diagnostics) *git.GitPullRequestSearchCriteria {
	criteria := &git.GitPullRequestSearchCriteria{
		CreatorId:          gitPullRequestsGUID("creator_id", config.CreatorID, diags),
		ReviewerId:         gitPullRequestsGUID("reviewer_id", config.ReviewerID, diags),
		SourceRepositoryId: gitPullRequestsGUID("source_repository_id", config.SourceRepositoryID, diags),
	}
	if !config.Status.IsNull() {
		criteria.Status = (*git.PullRequestStatus)(converter.String(config.Status.ValueString()))
	}
	if !config.SourceBranch.IsNull() {
		criteria.SourceRefName = converter.String(config.SourceBranch.ValueString())
	}
	if !config.TargetBranch.IsNull() {
		criteria.TargetRefName = converter.String(config.TargetBranch.ValueString())
	}
	return criteria
}

// gitPullRequestsPage reads one page of the search: of the repository when one is named, else of the project.
func (d *gitPullRequestsDataSource) page(ctx context.Context, config gitPullRequestsModel, criteria *git.GitPullRequestSearchCriteria, skip, top int) ([]git.GitPullRequest, error) {
	var found *[]git.GitPullRequest
	var err error
	if config.RepositoryID.IsNull() {
		found, err = d.client.GitReposClient.GetPullRequestsByProject(ctx, git.GetPullRequestsByProjectArgs{
			Project:        converter.String(config.ProjectID.ValueString()),
			SearchCriteria: criteria,
			Skip:           converter.Int(skip),
			Top:            converter.Int(top),
		})
	} else {
		found, err = d.client.GitReposClient.GetPullRequests(ctx, git.GetPullRequestsArgs{
			Project:        converter.String(config.ProjectID.ValueString()),
			RepositoryId:   converter.String(config.RepositoryID.ValueString()),
			SearchCriteria: criteria,
			Skip:           converter.Int(skip),
			Top:            converter.Int(top),
		})
	}
	if err != nil || found == nil {
		return nil, err
	}
	return *found, nil
}

// gitPullRequestsItem maps one pull request.
func gitPullRequestsItem(pr git.GitPullRequest) (attr.Value, diag.Diagnostics) {
	id := types.Int64Null()
	if pr.PullRequestId != nil {
		id = types.Int64Value(int64(*pr.PullRequestId))
	}
	status, mergeStatus := types.StringNull(), types.StringNull()
	if pr.Status != nil {
		status = types.StringValue(string(*pr.Status))
	}
	if pr.MergeStatus != nil {
		mergeStatus = types.StringValue(string(*pr.MergeStatus))
	}
	repo := types.StringNull()
	if pr.Repository != nil && pr.Repository.Id != nil {
		repo = types.StringValue(pr.Repository.Id.String())
	}
	lastMerge := types.StringNull()
	if pr.LastMergeCommit != nil {
		lastMerge = gitPullRequestStatusesString(pr.LastMergeCommit.CommitId)
	}
	return types.ObjectValue(gitPullRequestsItemAttrTypes, map[string]attr.Value{
		"pull_request_id":      id,
		"title":                gitPullRequestStatusesString(pr.Title),
		"description":          gitPullRequestStatusesString(pr.Description),
		"status":               status,
		"is_draft":             types.BoolValue(pr.IsDraft != nil && *pr.IsDraft),
		"source_branch":        gitPullRequestStatusesString(pr.SourceRefName),
		"target_branch":        gitPullRequestStatusesString(pr.TargetRefName),
		"repository_id":        repo,
		"merge_status":         mergeStatus,
		"artifact_id":          gitPullRequestStatusesString(pr.ArtifactId),
		"last_merge_commit_id": lastMerge,
		"created_by":           gitPullRequestIdentity(pr.CreatedBy),
		"creation_date":        gitPullRequestTime(pr.CreationDate),
		"closed_date":          gitPullRequestTime(pr.ClosedDate),
	})
}

// gitPullRequestsID is a stable ID of the search.
func gitPullRequestsID(config gitPullRequestsModel) string {
	parts := []string{
		config.ProjectID.ValueString(), config.RepositoryID.ValueString(), config.Status.ValueString(),
		config.CreatorID.ValueString(), config.ReviewerID.ValueString(), config.SourceBranch.ValueString(),
		config.TargetBranch.ValueString(), config.SourceRepositoryID.ValueString(),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (d *gitPullRequestsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitPullRequestsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	criteria := gitPullRequestsCriteria(config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	limit := gitPullRequestsDefaultMax
	if !config.MaxResults.IsNull() {
		limit = int(config.MaxResults.ValueInt64())
	}

	items := make([]attr.Value, 0)
	for len(items) < limit {
		top := min(gitPullRequestsPageSize, limit-len(items))
		found, err := d.page(ctx, config, criteria, len(items), top)
		if err != nil {
			resp.Diagnostics.AddError("Error reading pull requests", fmt.Sprintf("Searching the pull requests of %s: %v", config.ProjectID.ValueString(), err))
			return
		}
		for _, pr := range found {
			item, diags := gitPullRequestsItem(pr)
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, item)
		}
		if len(found) < top {
			break
		}
	}

	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPullRequestsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(gitPullRequestsID(config))
	state.PullRequests = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
