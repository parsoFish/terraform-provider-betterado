package branch

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*AutoReviewersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AutoReviewersDataSource)(nil)
)

// AutoReviewersDataSource is the framework data source for
// betterado_branch_policy_auto_reviewers: one "Required reviewers" policy
// configuration, with its settings decoded to the resource's attributes.
type AutoReviewersDataSource struct {
	client *client.AggregatedClient
}

// NewAutoReviewersDataSource returns a new datasource.DataSource for betterado_branch_policy_auto_reviewers.
func NewAutoReviewersDataSource() datasource.DataSource {
	return &AutoReviewersDataSource{}
}

func (d *AutoReviewersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branch_policy_auto_reviewers"
}

func (d *AutoReviewersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *AutoReviewersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	boolAttr := func(desc string) schema.Attribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one Required reviewers branch policy configuration.",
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
						"auto_reviewer_ids":           schema.ListAttribute{Computed: true, ElementType: types.StringType},
						"path_filters":                schema.ListAttribute{Computed: true, ElementType: types.StringType},
						"message":                     schema.StringAttribute{Computed: true},
						"submitter_can_vote":          schema.BoolAttribute{Computed: true},
						"minimum_number_of_reviewers": schema.Int64Attribute{Computed: true},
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

func (d *AutoReviewersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model autoReviewersModel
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
		resp.Diagnostics.AddError("Error reading branch policy auto reviewers", err.Error())
		return
	}
	if cfg == nil || cfg.Type == nil || cfg.Type.Id == nil || *cfg.Type.Id != AutoReviewers {
		resp.Diagnostics.AddError("Wrong policy type",
			fmt.Sprintf("policy configuration %d is not a required reviewers policy (type %s)", policyID, AutoReviewers))
		return
	}

	resp.Diagnostics.Append(flattenAutoReviewers(ctx, &model, cfg, &projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
