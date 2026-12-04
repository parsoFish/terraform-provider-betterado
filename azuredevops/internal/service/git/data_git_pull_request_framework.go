package git

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &gitPullRequestDataSource{}
	_ datasource.DataSourceWithConfigure = &gitPullRequestDataSource{}
)

// gitPullRequestDataSource is the framework implementation of betterado_git_pull_request (data source).
type gitPullRequestDataSource struct {
	clients *client.AggregatedClient
}

// NewGitPullRequestDataSource returns the data source registered with the framework provider.
func NewGitPullRequestDataSource() datasource.DataSource {
	return &gitPullRequestDataSource{}
}

func (d *gitPullRequestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_git_pull_request"
}

func (d *gitPullRequestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.clients = clients
}

// Schema defines the data source: the attributes of the resource, all read-only, found by the pull
// request ID alone or together with the repository.
func (d *gitPullRequestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	var resourceSchema resource.SchemaResponse
	(&gitPullRequestResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resourceSchema)

	attributes := make(map[string]dschema.Attribute, len(resourceSchema.Schema.Attributes))
	for name, a := range resourceSchema.Schema.Attributes {
		attributes[name] = gitPullRequestDataAttribute(a)
	}
	attributes["pull_request_id"] = dschema.Int64Attribute{
		Required:    true,
		Description: "The numeric ID of the pull request.",
	}
	attributes["project_id"] = dschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "The ID of the project that holds the repository. Read from the pull request when unset.",
	}
	attributes["repository_id"] = dschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: "The ID of the repository that holds the target branch. When unset, the pull request is found by its ID alone.",
	}
	resp.Schema = dschema.Schema{
		Description: "Reads a pull request of an Azure DevOps Git repository.",
		Attributes:  attributes,
	}
}

// gitPullRequestDataAttribute is the read-only data source attribute of a resource attribute.
func gitPullRequestDataAttribute(a rschema.Attribute) dschema.Attribute {
	switch v := a.(type) {
	case rschema.StringAttribute:
		return dschema.StringAttribute{Computed: true, Description: v.Description}
	case rschema.BoolAttribute:
		return dschema.BoolAttribute{Computed: true, Description: v.Description}
	case rschema.Int64Attribute:
		return dschema.Int64Attribute{Computed: true, Description: v.Description}
	case rschema.SetAttribute:
		return dschema.SetAttribute{Computed: true, ElementType: v.ElementType, Description: v.Description}
	case rschema.ListAttribute:
		return dschema.ListAttribute{Computed: true, ElementType: v.ElementType, Description: v.Description}
	case rschema.MapAttribute:
		return dschema.MapAttribute{Computed: true, ElementType: v.ElementType, Description: v.Description}
	case rschema.SingleNestedAttribute:
		nested := make(map[string]dschema.Attribute, len(v.Attributes))
		for name, inner := range v.Attributes {
			nested[name] = gitPullRequestDataAttribute(inner)
		}
		return dschema.SingleNestedAttribute{Computed: true, Attributes: nested, Description: v.Description}
	case rschema.ListNestedAttribute:
		nested := make(map[string]dschema.Attribute, len(v.NestedObject.Attributes))
		for name, inner := range v.NestedObject.Attributes {
			nested[name] = gitPullRequestDataAttribute(inner)
		}
		return dschema.ListNestedAttribute{Computed: true, NestedObject: dschema.NestedAttributeObject{Attributes: nested}, Description: v.Description}
	default:
		// A resource attribute of a kind that is not mapped: fail loudly when the schema is built, not at read time.
		panic(fmt.Sprintf("betterado_git_pull_request data source: no mapping for attribute type %T", a))
	}
}

// Read looks the pull request up and maps it, with its labels, work items and properties.
func (d *gitPullRequestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg gitPullRequestModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	reader := &gitPullRequestResource{clients: d.clients}
	pullRequestID := int(cfg.PullRequestID.ValueInt64())

	var (
		pr  *git.GitPullRequest
		err error
	)
	if gitPullRequestKnown(cfg.RepositoryID) {
		pr, err = reader.getPullRequest(ctx, gitPullRequestRef{
			project: cfg.ProjectID.ValueString(), repo: cfg.RepositoryID.ValueString(), id: pullRequestID,
		})
	} else {
		args := git.GetPullRequestByIdArgs{PullRequestId: converter.Int(pullRequestID)}
		if gitPullRequestKnown(cfg.ProjectID) {
			args.Project = converter.String(cfg.ProjectID.ValueString())
		}
		pr, err = d.clients.GitReposClient.GetPullRequestById(ctx, args)
	}
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Pull request not found", fmt.Sprintf("Pull request %d does not exist: %v", pullRequestID, err))
			return
		}
		resp.Diagnostics.AddError("Error reading pull request", fmt.Sprintf("Reading pull request %d: %v", pullRequestID, err))
		return
	}
	if pr == nil || pr.PullRequestId == nil || pr.Repository == nil || pr.Repository.Id == nil {
		resp.Diagnostics.AddError("Error reading pull request", fmt.Sprintf("the service returned no repository for pull request %d", pullRequestID))
		return
	}

	// The parts behind routes of their own are addressed by the repository and project the service reported.
	ref := gitPullRequestRef{repo: pr.Repository.Id.String(), id: *pr.PullRequestId}
	if pr.Repository.Project != nil && pr.Repository.Project.Id != nil {
		ref.project = pr.Repository.Project.Id.String()
	}
	props, err := reader.attachPullRequestParts(ctx, ref, pr)
	if err != nil {
		resp.Diagnostics.AddError("Error reading pull request", err.Error())
		return
	}

	// The configured spelling of the project and repository stays: the data source's result must match its configuration.
	prev := gitPullRequestModel{ProjectID: cfg.ProjectID, RepositoryID: cfg.RepositoryID}
	model, diags := flattenGitPullRequest(prev, pr, false)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.Properties = gitPullRequestPropertyValue(props)
	model.PullRequestID = types.Int64Value(int64(pullRequestID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
