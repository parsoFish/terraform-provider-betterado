package build

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildSourcePullRequestDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildSourcePullRequestDataSource{}
)

// BuildSourcePullRequestDataSource is the framework data source for betterado_build_source_pull_request.
// It reads one pull request through a source provider, as the build service sees it.
type BuildSourcePullRequestDataSource struct {
	client *client.AggregatedClient
}

// NewBuildSourcePullRequestDataSource returns a new framework datasource.DataSource for
// betterado_build_source_pull_request.
func NewBuildSourcePullRequestDataSource() datasource.DataSource {
	return &BuildSourcePullRequestDataSource{}
}

type buildSourcePullRequestModel struct {
	ID                    types.String                `tfsdk:"id"`
	ProjectID             types.String                `tfsdk:"project_id"`
	ProviderName          types.String                `tfsdk:"provider_name"`
	PullRequestID         types.String                `tfsdk:"pull_request_id"`
	RepositoryID          types.String                `tfsdk:"repository_id"`
	ServiceEndpointID     types.String                `tfsdk:"service_endpoint_id"`
	Title                 types.String                `tfsdk:"title"`
	Description           types.String                `tfsdk:"description"`
	CurrentState          types.String                `tfsdk:"current_state"`
	Draft                 types.Bool                  `tfsdk:"draft"`
	SourceBranchRef       types.String                `tfsdk:"source_branch_ref"`
	TargetBranchRef       types.String                `tfsdk:"target_branch_ref"`
	SourceRepositoryOwner types.String                `tfsdk:"source_repository_owner"`
	TargetRepositoryOwner types.String                `tfsdk:"target_repository_owner"`
	Author                *buildSourcePullRequestUser `tfsdk:"author"`
}

type buildSourcePullRequestUser struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
}

func (d *BuildSourcePullRequestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_source_pull_request"
}

func (d *BuildSourcePullRequestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one pull request through a source provider, as the build service sees it: its " +
			"state, branches and title. Use it for providers the build service can query, such as `TfsGit` and `GitHub`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<provider_name>/<pull_request_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  build06NonEmptyValidators(),
			},
			"provider_name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the source provider, for example `TfsGit` or `GitHub`. See `betterado_build_source_providers`.",
				Validators:  build06NonEmptyValidators(),
			},
			"pull_request_id": schema.StringAttribute{
				Required:    true,
				Description: "The provider's identifier of the pull request.",
				Validators:  build06NonEmptyValidators(),
			},
			"repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "The provider's identifier (or name) of the repository that holds the pull request. `TfsGit` requires it.",
				Validators:  build06NonEmptyValidators(),
			},
			"service_endpoint_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the service connection to query. It can be left out for providers that need none, such as `TfsGit`.",
				Validators:  build06UUIDValidators(),
			},
			"title": schema.StringAttribute{
				Computed:    true,
				Description: "The title of the pull request.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the pull request.",
			},
			"current_state": schema.StringAttribute{
				Computed:    true,
				Description: "The state of the pull request, for example `Active`, `Completed` or `Abandoned`; the wording is the provider's.",
			},
			"draft": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the pull request is a draft. Unset when the provider does not report it.",
			},
			"source_branch_ref": schema.StringAttribute{
				Computed:    true,
				Description: "The source branch of the pull request.",
			},
			"target_branch_ref": schema.StringAttribute{
				Computed:    true,
				Description: "The target branch of the pull request.",
			},
			"source_repository_owner": schema.StringAttribute{
				Computed:    true,
				Description: "The owner of the source repository. Unset when the provider does not report it.",
			},
			"target_repository_owner": schema.StringAttribute{
				Computed:    true,
				Description: "The owner of the target repository. Unset when the provider does not report it.",
			},
			"author": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The author of the pull request. Unset when the provider does not report it.",
				Attributes: map[string]schema.Attribute{
					"id":           schema.StringAttribute{Computed: true, Description: "The ID of the author."},
					"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the author."},
					"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address) of the author."},
				},
			},
		},
	}
}

func (d *BuildSourcePullRequestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_source_pull_request")
}

func (d *BuildSourcePullRequestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_source_pull_request Read: provider client not configured")
		return
	}
	var model buildSourcePullRequestModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	endpointID, err := build06ServiceEndpointID(model.ServiceEndpointID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service_endpoint_id", err.Error())
		return
	}

	pr, err := d.client.BuildClient.GetPullRequest(ctx, build.GetPullRequestArgs{
		Project:           converter.String(model.ProjectID.ValueString()),
		ProviderName:      converter.String(model.ProviderName.ValueString()),
		PullRequestId:     converter.String(model.PullRequestID.ValueString()),
		RepositoryId:      build06OptionalString(model.RepositoryID),
		ServiceEndpointId: endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading build source pull request", err.Error())
		return
	}
	if pr == nil {
		resp.Diagnostics.AddError("Error reading build source pull request",
			"the service returned no pull request for id "+model.PullRequestID.ValueString())
		return
	}

	model.ID = types.StringValue(build06JoinID(model.ProjectID.ValueString(), model.ProviderName.ValueString(), model.PullRequestID.ValueString()))
	buildSourcePullRequestApply(&model, pr)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildSourcePullRequestApply copies the API pull request onto the model's computed attributes.
func buildSourcePullRequestApply(model *buildSourcePullRequestModel, pr *build.PullRequest) {
	model.Title = types.StringPointerValue(pr.Title)
	model.Description = types.StringPointerValue(pr.Description)
	model.CurrentState = types.StringPointerValue(pr.CurrentState)
	model.Draft = types.BoolPointerValue(pr.Draft)
	model.SourceBranchRef = types.StringPointerValue(pr.SourceBranchRef)
	model.TargetBranchRef = types.StringPointerValue(pr.TargetBranchRef)
	model.SourceRepositoryOwner = types.StringPointerValue(pr.SourceRepositoryOwner)
	model.TargetRepositoryOwner = types.StringPointerValue(pr.TargetRepositoryOwner)
	model.Author = buildSourcePullRequestAuthor(pr.Author)
}

// buildSourcePullRequestAuthor maps the API identity to the author object; nil stays null.
func buildSourcePullRequestAuthor(author *webapi.IdentityRef) *buildSourcePullRequestUser {
	if author == nil {
		return nil
	}
	return &buildSourcePullRequestUser{
		ID:          types.StringPointerValue(author.Id),
		DisplayName: types.StringPointerValue(author.DisplayName),
		UniqueName:  types.StringPointerValue(author.UniqueName),
	}
}
