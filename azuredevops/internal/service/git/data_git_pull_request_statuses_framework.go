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
	_ datasource.DataSource              = &gitPullRequestStatusesDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPullRequestStatusesDataSource{}
)

// NewGitPullRequestStatusesDataSource returns the betterado_git_pull_request_statuses data source.
func NewGitPullRequestStatusesDataSource() datasource.DataSource {
	return &gitPullRequestStatusesDataSource{}
}

type gitPullRequestStatusesDataSource struct {
	client *client.AggregatedClient
}

type gitPullRequestStatusesModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	RepositoryID  types.String `tfsdk:"repository_id"`
	PullRequestID types.Int64  `tfsdk:"pull_request_id"`
	IterationID   types.Int64  `tfsdk:"iteration_id"`
	Statuses      types.List   `tfsdk:"statuses"`
}

// gitPullRequestStatusesItemAttrTypes is the shape of one status.
var gitPullRequestStatusesItemAttrTypes = map[string]attr.Type{
	"status_id":     types.Int64Type,
	"context_name":  types.StringType,
	"context_genre": types.StringType,
	"state":         types.StringType,
	"description":   types.StringType,
	"target_url":    types.StringType,
	"iteration_id":  types.Int64Type,
	"created_by":    types.ObjectType{AttrTypes: gitPullRequestIdentityAttrTypes},
	"creation_date": types.StringType,
	"updated_date":  types.StringType,
}

func (d *gitPullRequestStatusesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request_statuses"
}

func (d *gitPullRequestStatusesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the statuses that services and tools reported on a pull request (a build, a policy check, a " +
			"scan), or on one iteration of it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<repository_id>/<pull_request_id>`, with `/<iteration_id>` when the statuses of one iteration are read.",
			},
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
			"iteration_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Read the statuses of this iteration of the pull request (1 is the first) instead of those of the pull request as a whole.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"statuses": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The statuses, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"status_id":     schema.Int64Attribute{Computed: true, Description: "The ID of the status."},
						"context_name":  schema.StringAttribute{Computed: true, Description: "The name of the status."},
						"context_genre": schema.StringAttribute{Computed: true, Description: "The genre of the status; null when it has none."},
						"state":         schema.StringAttribute{Computed: true, Description: "The state: `notSet`, `pending`, `succeeded`, `failed`, `error` or `notApplicable`."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the status; null when it has none."},
						"target_url":    schema.StringAttribute{Computed: true, Description: "The URL with the details of the status; null when it has none."},
						"iteration_id":  schema.Int64Attribute{Computed: true, Description: "The iteration the status is for; null for a status of the pull request as a whole."},
						"created_by": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that created the status.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"creation_date": schema.StringAttribute{Computed: true, Description: "When the status was created (RFC 3339)."},
						"updated_date":  schema.StringAttribute{Computed: true, Description: "When the status was last updated (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *gitPullRequestStatusesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// gitPullRequestStatusesString is a string the service may leave out or leave empty: null then.
func gitPullRequestStatusesString(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// gitPullRequestStatusesItem maps one status.
func gitPullRequestStatusesItem(status git.GitPullRequestStatus) (attr.Value, diag.Diagnostics) {
	genre, name := types.StringNull(), types.StringNull()
	if status.Context != nil {
		genre = gitPullRequestStatusesString(status.Context.Genre)
		name = gitPullRequestStatusesString(status.Context.Name)
	}
	state := types.StringNull()
	if status.State != nil {
		state = types.StringValue(string(*status.State))
	}
	id := types.Int64Null()
	if status.Id != nil {
		id = types.Int64Value(int64(*status.Id))
	}
	return types.ObjectValue(gitPullRequestStatusesItemAttrTypes, map[string]attr.Value{
		"status_id":     id,
		"context_name":  name,
		"context_genre": genre,
		"state":         state,
		"description":   gitPullRequestStatusesString(status.Description),
		"target_url":    gitPullRequestStatusesString(status.TargetUrl),
		"iteration_id":  gitPullRequestStatusIteration(types.Int64Null(), status.IterationId, false),
		"created_by":    gitPullRequestIdentity(status.CreatedBy),
		"creation_date": gitPullRequestTime(status.CreationDate),
		"updated_date":  gitPullRequestTime(status.UpdatedDate),
	})
}

func (d *gitPullRequestStatusesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config gitPullRequestStatusesModel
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
	project := config.ProjectID.ValueString()
	repo := config.RepositoryID.ValueString()
	prID := int(config.PullRequestID.ValueInt64())
	id := fmt.Sprintf("%s/%d", repo, prID)

	var statuses *[]git.GitPullRequestStatus
	var err error
	if config.IterationID.IsNull() {
		statuses, err = d.client.GitReposClient.GetPullRequestStatuses(ctx, git.GetPullRequestStatusesArgs{
			Project:       converter.String(project),
			RepositoryId:  converter.String(repo),
			PullRequestId: converter.Int(prID),
		})
	} else {
		iteration := int(config.IterationID.ValueInt64())
		id = fmt.Sprintf("%s/%d", id, iteration)
		statuses, err = d.client.GitReposClient.GetPullRequestIterationStatuses(ctx, git.GetPullRequestIterationStatusesArgs{
			Project:       converter.String(project),
			RepositoryId:  converter.String(repo),
			PullRequestId: converter.Int(prID),
			IterationId:   converter.Int(iteration),
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request statuses", fmt.Sprintf("Reading the statuses of pull request %d in %s: %v", prID, repo, err))
		return
	}

	items := make([]attr.Value, 0)
	if statuses != nil {
		for _, status := range *statuses {
			item, diags := gitPullRequestStatusesItem(status)
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, item)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: gitPullRequestStatusesItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := config
	state.ID = types.StringValue(id)
	state.Statuses = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
