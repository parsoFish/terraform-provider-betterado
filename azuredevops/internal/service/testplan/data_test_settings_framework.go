package testplan

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSettingsDataSource)(nil)
)

// TestSettingsDataSource is the terraform-plugin-framework implementation of
// data.betterado_test_settings: one test settings definition of a project, by id. Every
// project holds a default "Local Test Run" definition.
type TestSettingsDataSource struct {
	client *client.AggregatedClient
}

// NewTestSettingsDataSource returns a new datasource.DataSource.
func NewTestSettingsDataSource() datasource.DataSource {
	return &TestSettingsDataSource{}
}

func (d *TestSettingsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_settings"
}

func (d *TestSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a test settings definition of an Azure DevOps project by id.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the test settings.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"test_settings_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the test settings to read.",
				Validators:  []validator.String{stringvalidator.RegexMatches(testSettingsIDPattern, "must be a number")},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the test settings.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the test settings.",
			},
			"test_settings_content": schema.StringAttribute{
				Computed:    true,
				Description: "The content of the test settings: the XML of a .testsettings file.",
			},
			"is_public": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the test settings are public or private.",
			},
			"machine_roles": schema.StringAttribute{
				Computed:    true,
				Description: "The machine roles of the test settings, as XML.",
			},
		},
	}
}

func (d *TestSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSettingsDataModel is the state model of the data source.
type testSettingsDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	TestSettingsID      types.String `tfsdk:"test_settings_id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	TestSettingsContent types.String `tfsdk:"test_settings_content"`
	IsPublic            types.Bool   `tfsdk:"is_public"`
	MachineRoles        types.String `tfsdk:"machine_roles"`
}

func (d *TestSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSettingsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(model.TestSettingsID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid test_settings_id", err.Error())
		return
	}

	got, err := d.client.TestSettingsClient.GetTestSettingsByID(ctx, model.ProjectID.ValueString(), id)
	if err != nil {
		resp.Diagnostics.AddError("reading the test settings", err.Error())
		return
	}
	shared := testSettingsModel{}
	testSettingsFlatten(got, &shared)
	model.ID = types.StringValue(strconv.Itoa(id))
	model.Name = shared.Name
	model.Description = shared.Description
	model.TestSettingsContent = shared.TestSettingsContent
	model.IsPublic = shared.IsPublic
	model.MachineRoles = shared.MachineRoles
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
