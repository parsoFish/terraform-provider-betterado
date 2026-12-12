package testplan

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestConfigurationDataSource)(nil)
)

// TestConfigurationDataSource is the terraform-plugin-framework implementation of
// the betterado_test_configuration data source: one test configuration of a
// project, found by id or by name (so the default "Windows 10" configuration
// every project ships with can be referenced).
type TestConfigurationDataSource struct {
	client *client.AggregatedClient
}

// NewTestConfigurationDataSource returns a new datasource.DataSource for betterado_test_configuration.
func NewTestConfigurationDataSource() datasource.DataSource {
	return &TestConfigurationDataSource{}
}

func (d *TestConfigurationDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_configuration"
}

func (d *TestConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one test configuration of a project, by `configuration_id` or by `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"project_id": schema.StringAttribute{
				Required: true,
			},
			"configuration_id": schema.StringAttribute{
				Description: "Numeric id of the configuration. Exactly one of `configuration_id` and `name` is required.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the configuration. Exactly one of `configuration_id` and `name` is required.",
				Optional:    true,
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Computed: true,
			},
			"state": schema.StringAttribute{
				Description: "`active` or `inactive`.",
				Computed:    true,
			},
			"is_default": schema.BoolAttribute{
				Computed: true,
			},
			"values": schema.MapAttribute{
				Description: "Test variable name to selected value.",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (d *TestConfigurationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

// testConfigurationDataModel is the Terraform state model for the
// betterado_test_configuration data source.
type testConfigurationDataModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	ConfigurationID types.String `tfsdk:"configuration_id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	State           types.String `tfsdk:"state"`
	IsDefault       types.Bool   `tfsdk:"is_default"`
	Values          types.Map    `tfsdk:"values"`
}

func (d *TestConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testConfigurationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	var cfg *testplan.TestConfiguration
	var err error
	if !model.ConfigurationID.IsNull() && !model.ConfigurationID.IsUnknown() {
		cfg, err = d.testConfigurationByID(ctx, projectID, model.ConfigurationID.ValueString())
	} else {
		cfg, err = d.testConfigurationByName(ctx, projectID, model.Name.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading test configuration", err.Error())
		return
	}

	resp.Diagnostics.Append(flattenTestConfigurationData(ctx, &model, cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *TestConfigurationDataSource) testConfigurationByID(ctx context.Context, projectID, rawID string) (*testplan.TestConfiguration, error) {
	configID, err := strconv.Atoi(rawID)
	if err != nil || configID <= 0 {
		return nil, fmt.Errorf("configuration_id must be a positive numeric string, got %q", rawID)
	}
	cfg, err := d.client.TestPlanClient.GetTestConfigurationById(ctx, testplan.GetTestConfigurationByIdArgs{
		Project:             &projectID,
		TestConfigurationId: &configID,
	})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			return nil, fmt.Errorf("no test configuration with id %d in project %s", configID, projectID)
		}
		return nil, err
	}
	if cfg == nil {
		return nil, fmt.Errorf("no test configuration with id %d in project %s", configID, projectID)
	}
	return cfg, nil
}

// testConfigurationByName pages through the project's configurations for an
// exact (case-insensitive) name match; the service keeps names unique.
func (d *TestConfigurationDataSource) testConfigurationByName(ctx context.Context, projectID, name string) (*testplan.TestConfiguration, error) {
	var token *string
	for {
		page, err := d.client.TestPlanClient.GetTestConfigurations(ctx, testplan.GetTestConfigurationsArgs{
			Project:           &projectID,
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		if page == nil {
			break
		}
		for i := range page.Value {
			if strings.EqualFold(converter.ToString(page.Value[i].Name, ""), name) {
				return &page.Value[i], nil
			}
		}
		if page.ContinuationToken == "" {
			break
		}
		next := page.ContinuationToken
		token = &next
	}
	return nil, fmt.Errorf("no test configuration named %q in project %s", name, projectID)
}

// flattenTestConfigurationData maps an API configuration to the data source model.
func flattenTestConfigurationData(ctx context.Context, model *testConfigurationDataModel, cfg *testplan.TestConfiguration) (diags diag.Diagnostics) {
	if cfg.Id == nil {
		diags.AddError("Test configuration has no id", "The service returned a test configuration without an id.")
		return diags
	}
	model.ID = types.StringValue(strconv.Itoa(*cfg.Id))
	model.ConfigurationID = types.StringValue(strconv.Itoa(*cfg.Id))
	model.Name = types.StringValue(converter.ToString(cfg.Name, ""))
	model.Description = types.StringValue(converter.ToString(cfg.Description, ""))
	model.State = types.StringValue("")
	if cfg.State != nil {
		model.State = types.StringValue(string(*cfg.State))
	}
	model.IsDefault = types.BoolValue(cfg.IsDefault != nil && *cfg.IsDefault)

	valuesMap, d := types.MapValueFrom(ctx, types.StringType, testConfigurationValuesToMap(cfg))
	diags.Append(d...)
	model.Values = valuesMap
	return diags
}
