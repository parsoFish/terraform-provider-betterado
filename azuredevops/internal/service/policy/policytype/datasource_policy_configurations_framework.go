package policytype

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// policyConfigurationsMaxPages bounds the continuation-token loop, so a service
// that never stops returning a token cannot hold a plan forever.
const policyConfigurationsMaxPages = 1000

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*PolicyConfigurationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PolicyConfigurationsDataSource)(nil)
)

// PolicyConfigurationsDataSource is the framework data source for
// betterado_policy_configurations: every policy configuration of a project,
// including those created outside Terraform, optionally filtered.
type PolicyConfigurationsDataSource struct {
	client *client.AggregatedClient
}

// policyConfigurationsDataSourceModel is the Terraform model of betterado_policy_configurations.
type policyConfigurationsDataSourceModel struct {
	ID             types.String                  `tfsdk:"id"`
	ProjectID      types.String                  `tfsdk:"project_id"`
	PolicyTypeID   types.String                  `tfsdk:"policy_type_id"`
	Scope          types.String                  `tfsdk:"scope"`
	Configurations []policyConfigurationListItem `tfsdk:"configurations"`
}

// policyConfigurationListItem is one policy configuration in the list.
type policyConfigurationListItem struct {
	ID                  types.String `tfsdk:"id"`
	PolicyTypeID        types.String `tfsdk:"policy_type_id"`
	PolicyTypeName      types.String `tfsdk:"policy_type_name"`
	Revision            types.Int64  `tfsdk:"revision"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	SettingsJSON        types.String `tfsdk:"settings_json"`
}

// NewPolicyConfigurationsDataSource returns a new datasource.DataSource for betterado_policy_configurations.
func NewPolicyConfigurationsDataSource() datasource.DataSource {
	return &PolicyConfigurationsDataSource{}
}

func (d *PolicyConfigurationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_configurations"
}

func (d *PolicyConfigurationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = policyTypeClientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *PolicyConfigurationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the policy configurations of a project, including those created outside Terraform, optionally filtered by policy type or scope.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the project the policy configurations were read from.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the policy configurations are read from.",
			},
			"policy_type_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only return configurations of this policy type (a GUID; see the betterado_policy_types data source).",
			},
			"scope": schema.StringAttribute{
				Optional:    true,
				Description: "The legacy scope filter the service accepts on this route; it is passed through unchanged.",
			},
			"configurations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policy configurations, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                    schema.StringAttribute{Computed: true, Description: "The ID of the policy configuration."},
						"policy_type_id":        schema.StringAttribute{Computed: true, Description: "The ID of the policy type of the configuration."},
						"policy_type_name":      schema.StringAttribute{Computed: true, Description: "The display name of the policy type of the configuration."},
						"revision":              schema.Int64Attribute{Computed: true, Description: "The revision number of the configuration."},
						"enabled":               schema.BoolAttribute{Computed: true, Description: "Whether the policy is enabled."},
						"blocking":              schema.BoolAttribute{Computed: true, Description: "Whether the policy blocks completion of a pull request or push."},
						"is_enterprise_managed": schema.BoolAttribute{Computed: true, Description: "Whether the policy requires the Manage Enterprise Policies permission to edit."},
						"created_by":            schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the policy."},
						"created_date":          schema.StringAttribute{Computed: true, Description: "The time the policy was created (RFC 3339, UTC)."},
						"settings_json":         schema.StringAttribute{Computed: true, Description: "The policy settings as a JSON document, with keys in sorted order; the settings differ for every policy type."},
					},
				},
			},
		},
	}
}

func (d *PolicyConfigurationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model policyConfigurationsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	args := policy.GetPolicyConfigurationsArgs{Project: &projectID}
	if !model.PolicyTypeID.IsNull() && !model.PolicyTypeID.IsUnknown() {
		typeID, err := uuid.Parse(model.PolicyTypeID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("policy_type_id"), "Invalid policy type ID",
				fmt.Sprintf("policy_type_id must be the GUID of a policy type, got %q", model.PolicyTypeID.ValueString()))
			return
		}
		args.PolicyType = &typeID
	}
	if !model.Scope.IsNull() && !model.Scope.IsUnknown() {
		scope := model.Scope.ValueString()
		args.Scope = &scope
	}

	all, err := d.listAll(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading policy configurations",
			fmt.Sprintf("listing policy configurations of project %s: %s", projectID, err))
		return
	}

	items := make([]policyConfigurationListItem, 0, len(all))
	for i := range all {
		item, err := flattenPolicyConfigurationListItem(&all[i])
		if err != nil {
			resp.Diagnostics.AddError("Error reading policy configurations", err.Error())
			return
		}
		items = append(items, item)
	}

	model.ID = types.StringValue(projectID)
	model.Configurations = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll pages through the service with the continuation token until it stops
// returning one. Deleted configurations are dropped.
func (d *PolicyConfigurationsDataSource) listAll(ctx context.Context, args policy.GetPolicyConfigurationsArgs) ([]policy.PolicyConfiguration, error) {
	var all []policy.PolicyConfiguration
	seen := map[string]bool{}
	for page := 0; page < policyConfigurationsMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		got, err := d.client.PolicyClient.GetPolicyConfigurations(d.client.Ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		for _, cfg := range got.Value {
			if cfg.IsDeleted != nil && *cfg.IsDeleted {
				continue
			}
			all = append(all, cfg)
		}
		token := got.ContinuationToken
		if token == "" {
			return all, nil
		}
		if seen[token] {
			return nil, fmt.Errorf("the service returned continuation token %q twice", token)
		}
		seen[token] = true
		args.ContinuationToken = &token
	}
	return nil, fmt.Errorf("more than %d pages of policy configurations", policyConfigurationsMaxPages)
}

// flattenPolicyConfigurationListItem maps an SDK policy configuration to its
// list element. An absent field becomes null.
func flattenPolicyConfigurationListItem(cfg *policy.PolicyConfiguration) (policyConfigurationListItem, error) {
	item := policyConfigurationListItem{
		ID:                  types.StringNull(),
		PolicyTypeID:        types.StringNull(),
		PolicyTypeName:      types.StringNull(),
		Revision:            types.Int64Null(),
		Enabled:             types.BoolNull(),
		Blocking:            types.BoolNull(),
		IsEnterpriseManaged: types.BoolNull(),
		CreatedBy:           types.StringNull(),
		CreatedDate:         types.StringNull(),
		SettingsJSON:        types.StringNull(),
	}
	if cfg.Id != nil {
		item.ID = types.StringValue(fmt.Sprintf("%d", *cfg.Id))
	}
	if cfg.Type != nil {
		if cfg.Type.Id != nil {
			item.PolicyTypeID = types.StringValue(cfg.Type.Id.String())
		}
		if cfg.Type.DisplayName != nil {
			item.PolicyTypeName = types.StringValue(*cfg.Type.DisplayName)
		}
	}
	if cfg.Revision != nil {
		item.Revision = types.Int64Value(int64(*cfg.Revision))
	}
	if cfg.IsEnabled != nil {
		item.Enabled = types.BoolValue(*cfg.IsEnabled)
	}
	if cfg.IsBlocking != nil {
		item.Blocking = types.BoolValue(*cfg.IsBlocking)
	}
	if cfg.IsEnterpriseManaged != nil {
		item.IsEnterpriseManaged = types.BoolValue(*cfg.IsEnterpriseManaged)
	}
	if cfg.CreatedBy != nil && cfg.CreatedBy.DisplayName != nil {
		item.CreatedBy = types.StringValue(*cfg.CreatedBy.DisplayName)
	}
	if cfg.CreatedDate != nil {
		item.CreatedDate = types.StringValue(cfg.CreatedDate.Time.UTC().Format(time.RFC3339))
	}
	if cfg.Settings != nil {
		raw, err := json.Marshal(cfg.Settings)
		if err != nil {
			return item, fmt.Errorf("encoding the settings of policy configuration %s: %w", item.ID.ValueString(), err)
		}
		item.SettingsJSON = types.StringValue(string(raw))
	}
	return item, nil
}
