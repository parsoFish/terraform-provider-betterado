package approvalsandchecks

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

var (
	_ datasource.DataSource              = (*CheckConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CheckConfigurationDataSource)(nil)
)

// CheckConfigurationDataSource reads one check configuration of any type by id.
type CheckConfigurationDataSource struct {
	client *client.AggregatedClient
}

func NewCheckConfigurationDataSource() datasource.DataSource {
	return &CheckConfigurationDataSource{}
}

func (d *CheckConfigurationDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_configuration"
}

func (d *CheckConfigurationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := checkConfigDataClient(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *CheckConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := checkConfigEntryAttributes("id")
	attrs["project_id"] = schema.StringAttribute{
		Required:    true,
		Description: "The id or name of the project.",
		Validators:  checkConfigNotBlankValidators(),
	}
	attrs["id"] = schema.StringAttribute{
		Required:    true,
		Description: checkConfigEntryDescriptions["id"],
		Validators:  []validator.String{stringvalidator.RegexMatches(checkConfigIDPattern, "must be a whole number")},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one check configuration of any type (approval, branch control, business hours, exclusive lock, required template, Invoke REST API or a task check) by its id.",
		Attributes:  attrs,
	}
}

// checkConfigurationDataModel is the state of betterado_check_configuration.
type checkConfigurationDataModel struct {
	ProjectID          types.String `tfsdk:"project_id"`
	ID                 types.String `tfsdk:"id"`
	CheckTypeID        types.String `tfsdk:"check_type_id"`
	CheckTypeName      types.String `tfsdk:"check_type_name"`
	TargetResourceID   types.String `tfsdk:"target_resource_id"`
	TargetResourceType types.String `tfsdk:"target_resource_type"`
	DisplayName        types.String `tfsdk:"display_name"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	Version            types.Int64  `tfsdk:"version"`
	SettingsJSON       types.String `tfsdk:"settings_json"`
	CreatedBy          types.String `tfsdk:"created_by"`
	CreatedOn          types.String `tfsdk:"created_on"`
	ModifiedBy         types.String `tfsdk:"modified_by"`
	ModifiedOn         types.String `tfsdk:"modified_on"`
	Issue              types.Object `tfsdk:"issue"`
}

func (d *CheckConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg checkConfigurationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := cfg.ProjectID.ValueString()
	id, err := strconv.Atoi(cfg.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check id", fmt.Sprintf("check id must be an integer, got %q", cfg.ID.ValueString()))
		return
	}

	check, notFound, err := readCheckFromAPI(d.client, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading check configuration", err.Error())
		return
	}
	if notFound {
		resp.Diagnostics.AddError("Check configuration not found", fmt.Sprintf("check configuration %d was not found in project %s", id, projectID))
		return
	}
	entry, err := flattenCheckConfigEntry(check)
	if err != nil {
		resp.Diagnostics.AddError("Error flattening check configuration", err.Error())
		return
	}
	state := checkConfigurationDataModel{
		ProjectID: cfg.ProjectID, ID: entry.ID,
		CheckTypeID: entry.CheckTypeID, CheckTypeName: entry.CheckTypeName,
		TargetResourceID: entry.TargetResourceID, TargetResourceType: entry.TargetResourceType,
		DisplayName: entry.DisplayName, Timeout: entry.Timeout, Version: entry.Version,
		SettingsJSON: entry.SettingsJSON, CreatedBy: entry.CreatedBy, CreatedOn: entry.CreatedOn,
		ModifiedBy: entry.ModifiedBy, ModifiedOn: entry.ModifiedOn, Issue: entry.Issue,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
