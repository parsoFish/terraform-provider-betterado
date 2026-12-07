package testplan

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TestSettingsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TestSettingsListDataSource)(nil)
)

// TestSettingsListDataSource is the terraform-plugin-framework implementation of the
// betterado_test_settings_list data source.
type TestSettingsListDataSource struct {
	client *client.AggregatedClient
}

// NewTestSettingsListDataSource returns a new datasource.DataSource for betterado_test_settings_list.
func NewTestSettingsListDataSource() datasource.DataSource {
	return &TestSettingsListDataSource{}
}

func (d *TestSettingsListDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_test_settings_list"
}

func (d *TestSettingsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the test settings of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"test_settings": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The test settings of the project, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                schema.StringAttribute{Computed: true, Description: "The test settings id."},
						"name":              schema.StringAttribute{Computed: true, Description: "The test settings name."},
						"description":       schema.StringAttribute{Computed: true, Description: "The description."},
						"area_path":         schema.StringAttribute{Computed: true, Description: "The area path."},
						"is_public":         schema.BoolAttribute{Computed: true, Description: "Whether the test settings are public (visible to every user) or private."},
						"machine_roles":     schema.StringAttribute{Computed: true, Description: "The machine roles, as the XML the service stores."},
						"content":           schema.StringAttribute{Computed: true, Description: "The test settings content, as the XML the service stores."},
						"created_date":      schema.StringAttribute{Computed: true, Description: "When the test settings were created (RFC 3339), empty when the service does not say."},
						"last_updated_date": schema.StringAttribute{Computed: true, Description: "When the test settings were last updated (RFC 3339), empty when the service does not say."},
					},
				},
			},
		},
	}
}

func (d *TestSettingsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// testSettingsListItemModel is one entry of the test_settings attribute.
type testSettingsListItemModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	AreaPath        types.String `tfsdk:"area_path"`
	IsPublic        types.Bool   `tfsdk:"is_public"`
	MachineRoles    types.String `tfsdk:"machine_roles"`
	Content         types.String `tfsdk:"content"`
	CreatedDate     types.String `tfsdk:"created_date"`
	LastUpdatedDate types.String `tfsdk:"last_updated_date"`
}

// testSettingsListModel is the Terraform state model for betterado_test_settings_list.
type testSettingsListModel struct {
	ID           types.String                `tfsdk:"id"`
	ProjectID    types.String                `tfsdk:"project_id"`
	TestSettings []testSettingsListItemModel `tfsdk:"test_settings"`
}

func (d *TestSettingsListDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model testSettingsListModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	settings, err := d.client.TestSettingsListClient.ListTestSettings(d.client.Ctx, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading test settings", err.Error())
		return
	}

	model.ID = types.StringValue(projectID)
	model.TestSettings = flattenTestSettingsList(settings)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTestSettingsList maps the API response to the state entries.
func flattenTestSettingsList(settings []test.TestSettings2) []testSettingsListItemModel {
	items := make([]testSettingsListItemModel, 0, len(settings))
	for _, s := range settings {
		item := testSettingsListItemModel{
			Name:            types.StringValue(converter.ToString(s.TestSettingsName, "")),
			Description:     types.StringValue(converter.ToString(s.Description, "")),
			AreaPath:        types.StringValue(converter.ToString(s.AreaPath, "")),
			IsPublic:        types.BoolValue(s.IsPublic != nil && *s.IsPublic),
			MachineRoles:    types.StringValue(converter.ToString(s.MachineRoles, "")),
			Content:         types.StringValue(converter.ToString(s.TestSettingsContent, "")),
			CreatedDate:     types.StringValue(""),
			LastUpdatedDate: types.StringValue(""),
		}
		if s.TestSettingsId != nil {
			item.ID = types.StringValue(strconv.Itoa(*s.TestSettingsId))
		} else {
			item.ID = types.StringValue("")
		}
		if s.CreatedDate != nil && !s.CreatedDate.Time.IsZero() {
			item.CreatedDate = types.StringValue(s.CreatedDate.Time.UTC().Format(time.RFC3339))
		}
		if s.LastUpdatedDate != nil && !s.LastUpdatedDate.Time.IsZero() {
			item.LastUpdatedDate = types.StringValue(s.LastUpdatedDate.Time.UTC().Format(time.RFC3339))
		}
		items = append(items, item)
	}
	return items
}
