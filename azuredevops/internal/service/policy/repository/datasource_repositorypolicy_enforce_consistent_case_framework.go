package repository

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
	_ datasource.DataSource              = (*EnforceConsistentCaseDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*EnforceConsistentCaseDataSource)(nil)
)

// EnforceConsistentCaseDataSource is the framework data source for
// betterado_repository_policy_case_enforcement: one "Git repository settings"
// policy configuration, with its settings decoded to the resource's attributes.
type EnforceConsistentCaseDataSource struct {
	client *client.AggregatedClient
}

// NewEnforceConsistentCaseDataSource returns a new datasource.DataSource.
func NewEnforceConsistentCaseDataSource() datasource.DataSource {
	return &EnforceConsistentCaseDataSource{}
}

func (d *EnforceConsistentCaseDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_repository_policy_case_enforcement"
}

func (d *EnforceConsistentCaseDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *EnforceConsistentCaseDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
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
			Description: "Whether the policy blocks a push that breaks it.",
		},
		"repository_ids": schema.ListAttribute{
			ElementType: types.StringType,
			Computed:    true,
			Description: "The repositories the policy applies to; empty for a project-wide policy.",
		},
		"enforce_consistent_case": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether a push that adds a file or folder whose name differs from an existing one only by case is refused.",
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
	}
	for name, a := range caseEnforceDataSettingsAttributes() {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{
		Description: "Reads one Git repository settings (case enforcement) repository policy configuration.",
		Attributes:  attrs,
	}
}

func (d *EnforceConsistentCaseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model enforceConsistentCaseModel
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
		resp.Diagnostics.AddError("Error reading repository policy case enforcement", err.Error())
		return
	}
	if cfg == nil || cfg.Type == nil || cfg.Type.Id == nil || *cfg.Type.Id != CaseEnforcement {
		resp.Diagnostics.AddError("Wrong policy type",
			fmt.Sprintf("policy configuration %d is not a Git repository settings (case enforcement) policy (type %s)", policyID, CaseEnforcement))
		return
	}

	resp.Diagnostics.Append(flattenEnforceConsistentCase(ctx, &model, cfg, &projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
