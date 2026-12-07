package repository

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*SecretsScanningDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SecretsScanningDataSource)(nil)

	secretsScanningConfigurationIDRegexp = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// SecretsScanningDataSource reads one secrets scanning policy configuration by
// ID. It shares its type name with the resource of the same policy type.
type SecretsScanningDataSource struct {
	client  *client.AggregatedClient
	flavour secretsScanningFlavour
}

// NewSecretsScanningDataSource returns the betterado_repository_policy_secrets_scanning data source.
func NewSecretsScanningDataSource() datasource.DataSource {
	return &SecretsScanningDataSource{flavour: secretsScanningPrimary}
}

// NewSecretsScanningAltDataSource returns the betterado_repository_policy_secrets_scanning_alt data source.
func NewSecretsScanningAltDataSource() datasource.DataSource {
	return &SecretsScanningDataSource{flavour: secretsScanningAlternate}
}

func (d *SecretsScanningDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = d.flavour.typeName
}

func (d *SecretsScanningDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SecretsScanningDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: fmt.Sprintf("Reads a secrets scanning restriction policy configuration (policy type %s) of a project.", d.flavour.typeID),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the policy configuration.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(secretsScanningConfigurationIDRegexp, "must be a positive integer"),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the policy configuration belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy is enabled.",
			},
			"blocking": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy is blocking.",
			},
			"repository_ids": schema.ListAttribute{
				ElementType: types.StringType,
				Computed:    true,
				Description: "The repositories the policy applies to; empty for a project-wide policy.",
			},
			"is_enterprise_managed": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the policy requires the Manage Enterprise Policies permission to create, edit or delete.",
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
		},
	}
}

func (d *SecretsScanningDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model secretsScanningModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	policyID, err := strconv.Atoi(model.ID.ValueString())
	if err != nil || policyID < 1 {
		resp.Diagnostics.AddError("Invalid policy ID",
			fmt.Sprintf("the policy configuration ID %q is not a positive integer", model.ID.ValueString()))
		return
	}
	projectID := model.ProjectID.ValueString()
	pc, err := d.client.PolicyClient.GetPolicyConfiguration(d.client.Ctx, policy.GetPolicyConfigurationArgs{
		Project: &projectID, ConfigurationId: &policyID,
	})
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Policy configuration not found",
			fmt.Sprintf("project %q has no policy configuration %d", projectID, policyID))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+d.flavour.label, err.Error())
		return
	}
	resp.Diagnostics.Append(flattenSecretsScanning(ctx, d.flavour, &model, pc, projectID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
