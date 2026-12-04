package branch

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*MinReviewersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*MinReviewersDataSource)(nil)
)

// MinReviewersDataSource is the framework data source for
// betterado_branch_policy_min_reviewers: one "Minimum number of reviewers"
// policy configuration, with its settings decoded to the resource's attributes.
type MinReviewersDataSource struct {
	client *client.AggregatedClient
}

// NewMinReviewersDataSource returns a new datasource.DataSource for betterado_branch_policy_min_reviewers.
func NewMinReviewersDataSource() datasource.DataSource {
	return &MinReviewersDataSource{}
}

func (d *MinReviewersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branch_policy_min_reviewers"
}

func (d *MinReviewersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *MinReviewersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	boolAttr := func(desc string) schema.Attribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one Minimum number of reviewers branch policy configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the policy configuration.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the policy.",
			},
			"enabled":               boolAttr("Whether the policy is enabled."),
			"blocking":              boolAttr("Whether the policy blocks completion of a pull request."),
			"is_enterprise_managed": boolAttr("Whether the policy requires the Manage Enterprise Policies permission to edit."),
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the policy configuration.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the policy.",
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the policy was created (RFC 3339, UTC).",
			},
			"settings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policy settings (one element).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reviewer_count":                         schema.Int64Attribute{Computed: true},
						"submitter_can_vote":                     schema.BoolAttribute{Computed: true},
						"allow_completion_with_rejects_or_waits": schema.BoolAttribute{Computed: true},
						"on_last_iteration_require_vote":         schema.BoolAttribute{Computed: true},
						"on_each_iteration_require_vote":         schema.BoolAttribute{Computed: true},
						"on_push_reset_approved_votes":           schema.BoolAttribute{Computed: true},
						"on_push_reset_all_votes":                schema.BoolAttribute{Computed: true},
						"last_pusher_cannot_approve":             schema.BoolAttribute{Computed: true},
						"scope": schema.ListNestedAttribute{
							Computed: true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"repository_id":  schema.StringAttribute{Computed: true},
									"repository_ref": schema.StringAttribute{Computed: true},
									"match_type":     schema.StringAttribute{Computed: true},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *MinReviewersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model minReviewersModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policyID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("id must be the integer ID of a policy configuration, got %q", model.ID.ValueString()))
		return
	}
	projectID := model.ProjectID.ValueString()

	cfg, err := d.client.PolicyClient.GetPolicyConfiguration(d.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project:         &projectID,
		ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) || (err == nil && cfg != nil && cfg.IsDeleted != nil && *cfg.IsDeleted) {
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("policy configuration %d not found in project %s", policyID, projectID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading branch policy min reviewers", err.Error())
		return
	}
	if cfg == nil || cfg.Type == nil || cfg.Type.Id == nil || *cfg.Type.Id != MinReviewerCount {
		resp.Diagnostics.AddError("Wrong policy type",
			fmt.Sprintf("policy configuration %d is not a minimum number of reviewers policy (type %s)", policyID, MinReviewerCount))
		return
	}

	resp.Diagnostics.Append(flattenMinReviewers(ctx, &model, cfg, &projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
