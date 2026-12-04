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
	_ datasource.DataSource              = (*scopeOnlyBranchPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*scopeOnlyBranchPolicyDataSource)(nil)
)

// scopeOnlyBranchPolicyDataSource reads one configuration of a scope-only
// branch policy type, decoded to the attributes of the matching resource.
type scopeOnlyBranchPolicyDataSource struct {
	kind   scopeOnlyBranchPolicyKind
	client *client.AggregatedClient
}

func (d *scopeOnlyBranchPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + d.kind.resourceSuffix
}

func (d *scopeOnlyBranchPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *scopeOnlyBranchPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Reads one %s branch policy configuration.", d.kind.label),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the policy configuration.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project that holds the policy.",
			},
			"enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy is enabled.",
			},
			"blocking": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy blocks a pull request that does not satisfy it.",
			},
			"is_enterprise_managed": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy requires the Manage Enterprise Policies permission to edit.",
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the policy configuration.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the current revision of the policy.",
			},
			"created_date": schema.StringAttribute{
				Computed:    true,
				Description: "The time the current revision of the policy was created (RFC 3339, UTC).",
			},
			"settings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policy settings: one entry holding the scope.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"scope": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The repositories and branches the policy applies to.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"repository_id": schema.StringAttribute{
										Computed:    true,
										Description: "The repository the scope applies to; empty for every repository of the project.",
									},
									"repository_ref": schema.StringAttribute{
										Computed:    true,
										Description: "The branch or branch prefix the scope applies to.",
									},
									"match_type": schema.StringAttribute{
										Computed:    true,
										Description: "How repository_ref is matched: Exact, Prefix or DefaultBranch.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *scopeOnlyBranchPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model scopeOnlyBranchPolicyModel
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
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading %s policy", d.kind.label), err.Error())
		return
	}

	resp.Diagnostics.Append(flattenScopeOnlyBranchPolicy(ctx, d.kind, &model, cfg, projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
