package git

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
)

// gitPullRequestIterationStatusModel is the Terraform state model of betterado_git_pull_request_iteration_status.
type gitPullRequestIterationStatusModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	RepositoryID  types.String `tfsdk:"repository_id"`
	PullRequestID types.Int64  `tfsdk:"pull_request_id"`
	IterationID   types.Int64  `tfsdk:"iteration_id"`
	ContextName   types.String `tfsdk:"context_name"`
	ContextGenre  types.String `tfsdk:"context_genre"`
	State         types.String `tfsdk:"state"`
	Description   types.String `tfsdk:"description"`
	TargetURL     types.String `tfsdk:"target_url"`
	StatusID      types.Int64  `tfsdk:"status_id"`
	CreatedBy     types.Object `tfsdk:"created_by"`
	CreationDate  types.String `tfsdk:"creation_date"`
	UpdatedDate   types.String `tfsdk:"updated_date"`
}

// Schema defines betterado_git_pull_request_iteration_status.
func (r *gitPullRequestIterationStatusResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Manages a status that a service or tool reports on one iteration of an Azure DevOps pull request " +
			"(a build, a policy check, a scan). A status is identified by its context (`context_genre` and " +
			"`context_name`): changing the context replaces the status, changing its state, description or " +
			"target URL updates it. Destroying the resource deletes the status.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource ID, `<project_id>/<repository_id>/<pull_request_id>/<iteration_id>/<status_id>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project that holds the repository.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"repository_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the repository that holds the target branch of the pull request.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"pull_request_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The numeric ID of the pull request.",
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"iteration_id": schema.Int64Attribute{
				Required:      true,
				Description:   "The ID of the iteration of the pull request the status is for; 1 is the first.",
				Validators:    []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"context_name": schema.StringAttribute{
				Required:      true,
				Description:   "The name of the status, for example `ci-build`.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"context_genre": schema.StringAttribute{
				Optional:      true,
				Description:   "The genre of the status, typically the service or tool that reports it, for example `continuous-integration`.",
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"state": schema.StringAttribute{
				Required:    true,
				Description: "The state of the status: `notSet`, `pending`, `succeeded`, `failed`, `error` or `notApplicable`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(git.GitStatusStateValues.NotSet),
					string(git.GitStatusStateValues.Pending),
					string(git.GitStatusStateValues.Succeeded),
					string(git.GitStatusStateValues.Failed),
					string(git.GitStatusStateValues.Error),
					string(git.GitStatusStateValues.NotApplicable),
				)},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "A description of the status, typically what it currently is.",
			},
			"target_url": schema.StringAttribute{
				Optional:    true,
				Description: "A URL with the details of the status.",
			},
			"status_id": schema.Int64Attribute{
				Computed:      true,
				Description:   "The numeric ID the service gave the status.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"created_by": schema.SingleNestedAttribute{
				Computed:      true,
				Description:   "The identity that created the status.",
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
					"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
					"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
				},
			},
			"creation_date": schema.StringAttribute{
				Computed:      true,
				Description:   "When the status was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the status was last updated (RFC 3339).",
			},
		},
	}
}
