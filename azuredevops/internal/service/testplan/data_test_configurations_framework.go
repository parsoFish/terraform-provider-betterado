package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// testConfigurationsMaxPages bounds the continuation-token loop of the list read.
const testConfigurationsMaxPages = 200

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestConfigurationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestConfigurationsDataSource)(nil)
)

// TestConfigurationsDataSource is the terraform-plugin-framework implementation of
// the betterado_test_configurations data source: every test configuration of a project.
type TestConfigurationsDataSource struct {
	client *client.AggregatedClient
}

// NewTestConfigurationsDataSource returns a new datasource.DataSource for betterado_test_configurations.
func NewTestConfigurationsDataSource() datasource.DataSource {
	return &TestConfigurationsDataSource{}
}

type testConfigurationsDataModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Configurations types.List   `tfsdk:"configurations"`
}

type testConfigurationsItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
	State       types.String `tfsdk:"state"`
	Values      types.Map    `tfsdk:"values"`
}

var testConfigurationsItemAttrTypes = map[string]attr.Type{
	"id":          types.StringType,
	"name":        types.StringType,
	"description": types.StringType,
	"is_default":  types.BoolType,
	"state":       types.StringType,
	"values":      types.MapType{ElemType: types.StringType},
}

func (d *TestConfigurationsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_configurations"
}

func (d *TestConfigurationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the test configurations of a project, including the default configuration every project starts with.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project whose test configurations are listed.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"configurations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The test configurations of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true, Description: "The id of the test configuration."},
						"name":        schema.StringAttribute{Computed: true, Description: "The name of the test configuration."},
						"description": schema.StringAttribute{Computed: true, Description: "The description of the test configuration."},
						"is_default":  schema.BoolAttribute{Computed: true, Description: "Whether the configuration is a default for new test plans."},
						"state":       schema.StringAttribute{Computed: true, Description: "The state of the test configuration, `active` or `inactive`; null when the service does not report it."},
						"values": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The configuration variables and their selected values.",
						},
					},
				},
			},
		},
	}
}

func (d *TestConfigurationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TestConfigurationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testConfigurationsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	configs, err := d.listAll(ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error listing test configurations", err.Error())
		return
	}

	list, diags := flattenTestConfigurationsList(ctx, configs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID)
	model.Configurations = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAll reads every page of the project's test configurations.
func (d *TestConfigurationsDataSource) listAll(ctx context.Context, projectID string) ([]testplan.TestConfiguration, error) {
	var all []testplan.TestConfiguration
	token := ""
	for page := 0; page < testConfigurationsMaxPages; page++ {
		args := testplan.GetTestConfigurationsArgs{Project: &projectID}
		if token != "" {
			args.ContinuationToken = &token
		}
		got, err := d.client.TestPlanClient.GetTestConfigurations(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return all, nil
		}
		all = append(all, got.Value...)
		if got.ContinuationToken == "" {
			return all, nil
		}
		token = got.ContinuationToken
	}
	return nil, fmt.Errorf("the service kept returning continuation tokens after %d pages", testConfigurationsMaxPages)
}

// flattenTestConfigurationsList maps the API configurations to the data source list.
func flattenTestConfigurationsList(ctx context.Context, configs []testplan.TestConfiguration) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	items := make([]testConfigurationsItemModel, 0, len(configs))
	for _, cfg := range configs {
		item := testConfigurationsItemModel{
			ID:          types.StringNull(),
			Name:        types.StringPointerValue(cfg.Name),
			Description: types.StringPointerValue(cfg.Description),
			IsDefault:   types.BoolValue(false),
			State:       types.StringNull(),
		}
		// The service leaves out a default flag that is false.
		if cfg.IsDefault != nil {
			item.IsDefault = types.BoolValue(*cfg.IsDefault)
		}
		if cfg.Id != nil {
			item.ID = types.StringValue(strconv.Itoa(*cfg.Id))
		}
		if cfg.State != nil {
			item.State = types.StringValue(string(*cfg.State))
		}
		values := map[string]string{}
		if cfg.Values != nil {
			for _, pair := range *cfg.Values {
				if pair.Name != nil && pair.Value != nil {
					values[*pair.Name] = *pair.Value
				}
			}
		}
		valuesMap, d := types.MapValueFrom(ctx, types.StringType, values)
		diags.Append(d...)
		item.Values = valuesMap
		items = append(items, item)
	}
	list, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: testConfigurationsItemAttrTypes}, items)
	diags.Append(d...)
	return list, diags
}
