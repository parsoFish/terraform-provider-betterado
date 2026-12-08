package branch

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*StatusCheckDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*StatusCheckDataSource)(nil)
)

// StatusCheckDataSource is the framework data source for betterado_branch_policy_status_check.
type StatusCheckDataSource struct {
	client *client.AggregatedClient
}

// NewStatusCheckDataSource returns a new datasource.DataSource for betterado_branch_policy_status_check.
func NewStatusCheckDataSource() datasource.DataSource {
	return &StatusCheckDataSource{}
}

// statusCheckDataModel is the tfsdk model of the data source.
type statusCheckDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	PolicyID            types.Int64  `tfsdk:"policy_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	Settings            types.List   `tfsdk:"settings"`
}

func (d *StatusCheckDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_branch_policy_status_check"
}

func (d *StatusCheckDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *StatusCheckDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing status check branch policy configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The policy configuration id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project that holds the policy.",
			},
			"policy_id": schema.Int64Attribute{
				Required:    true,
				Description: "The id of the status check policy configuration.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy is enabled.",
			},
			"blocking": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy blocks completion of a pull request.",
			},
			"is_enterprise_managed": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy requires the Manage Enterprise Policies permission to edit or delete.",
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
				Description: "The RFC 3339 timestamp of the current revision; the service resets it on every update.",
			},
			"settings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The status check settings, decoded to the attributes of the resource.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":                 schema.StringAttribute{Computed: true},
						"genre":                schema.StringAttribute{Computed: true},
						"author_id":            schema.StringAttribute{Computed: true},
						"invalidate_on_update": schema.BoolAttribute{Computed: true},
						"applicability":        schema.StringAttribute{Computed: true},
						"filename_patterns":    schema.ListAttribute{Computed: true, ElementType: types.StringType},
						"display_name":         schema.StringAttribute{Computed: true},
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

func (d *StatusCheckDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg statusCheckDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := cfg.ProjectID.ValueString()
	policyID := int(cfg.PolicyID.ValueInt64())
	pc, err := d.client.PolicyClient.GetPolicyConfiguration(d.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Status check policy not found",
			fmt.Sprintf("no policy configuration %d in project %q", policyID, projectID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading branch policy status check", err.Error())
		return
	}

	model, diags := statusCheckDataModelFromAPI(ctx, pc, projectID, policyID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// statusCheckDataModelFromAPI decodes a policy configuration into the data
// source model. It refuses a configuration that is deleted or is not of the
// status check policy type.
func statusCheckDataModelFromAPI(ctx context.Context, pc *policy.PolicyConfiguration, projectID string, policyID int) (statusCheckDataModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if pc == nil || pc.Id == nil {
		diags.AddError("Status check policy not found",
			fmt.Sprintf("the service returned no policy configuration %d in project %q", policyID, projectID))
		return statusCheckDataModel{}, diags
	}
	if pc.IsDeleted != nil && *pc.IsDeleted {
		diags.AddError("Status check policy not found",
			fmt.Sprintf("policy configuration %d in project %q is deleted", policyID, projectID))
		return statusCheckDataModel{}, diags
	}
	if pc.Type == nil || pc.Type.Id == nil || *pc.Type.Id != StatusCheck {
		diags.AddError("Not a status check policy",
			fmt.Sprintf("policy configuration %d in project %q is not of the status check policy type", policyID, projectID))
		return statusCheckDataModel{}, diags
	}

	shared, d := statusCheckSpec.Flatten(ctx, policybase.Values{}, pc, projectID)
	diags.Append(d...)
	if diags.HasError() {
		return statusCheckDataModel{}, diags
	}
	return statusCheckDataModel{
		ID:                  shared.String("id"),
		ProjectID:           shared.String("project_id"),
		PolicyID:            types.Int64Value(int64(policyID)),
		Enabled:             shared.Bool("enabled"),
		Blocking:            shared.Bool("blocking"),
		IsEnterpriseManaged: shared.Bool("is_enterprise_managed"),
		Revision:            shared.Int64("revision"),
		CreatedBy:           shared.String("created_by"),
		CreatedDate:         shared.String("created_date"),
		Settings:            shared.List("settings"),
	}, diags
}
