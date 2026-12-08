package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemTrackingFieldAllowedValuesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTrackingFieldAllowedValuesDataSource)(nil)
)

// WorkItemTrackingFieldAllowedValuesDataSource implements
// betterado_workitemtracking_field_allowed_values. The values are read from the
// work item type field route (`$expand=allowedValues`): the dedicated
// workItemFieldAllowedValues route answers 404 to every GET.
type WorkItemTrackingFieldAllowedValuesDataSource struct {
	client *client.AggregatedClient
}

// NewFieldAllowedValuesDataSource returns a new data source for
// betterado_workitemtracking_field_allowed_values.
func NewFieldAllowedValuesDataSource() datasource.DataSource {
	return &WorkItemTrackingFieldAllowedValuesDataSource{}
}

type witFieldAllowedValuesModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	WorkItemType   types.String `tfsdk:"work_item_type"`
	FieldName      types.String `tfsdk:"field_name"`
	Name           types.String `tfsdk:"name"`
	AllowedValues  []string     `tfsdk:"allowed_values"`
	DefaultValue   types.String `tfsdk:"default_value"`
	HelpText       types.String `tfsdk:"help_text"`
	AlwaysRequired types.Bool   `tfsdk:"always_required"`
}

func (d *WorkItemTrackingFieldAllowedValuesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtracking_field_allowed_values"
}

func (d *WorkItemTrackingFieldAllowedValuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the allowed values of a work item field as defined for one work item type of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID, work item type and field reference name joined with `/`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"work_item_type": schema.StringAttribute{
				Required:    true,
				Description: "The name of the work item type, such as `Bug`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"field_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the field, such as `System.State`.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "The friendly name of the field.",
			},
			"allowed_values": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The values the field accepts for the work item type, in the order the service returns them. Empty when the field accepts any value.",
			},
			"default_value": schema.StringAttribute{
				Computed:    true,
				Description: "The default value of the field, empty when it has none.",
			},
			"help_text": schema.StringAttribute{
				Computed:    true,
				Description: "The help text of the field.",
			},
			"always_required": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field always needs a value.",
			},
		},
	}
}

func (d *WorkItemTrackingFieldAllowedValuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := witReadConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *WorkItemTrackingFieldAllowedValuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtracking_field_allowed_values data source Read: provider client not configured")
		return
	}
	var model witFieldAllowedValuesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	witType := model.WorkItemType.ValueString()
	field := model.FieldName.ValueString()
	expand := workitemtracking.WorkItemTypeFieldsExpandLevelValues.AllowedValues

	got, err := d.client.WorkItemTrackingClient.GetWorkItemTypeFieldWithReferences(d.client.Ctx, workitemtracking.GetWorkItemTypeFieldWithReferencesArgs{
		Project: &project,
		Type:    &witType,
		Field:   &field,
		Expand:  &expand,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("reading field %q of work item type %q in project %s failed: %+v", field, witType, project, err))
		return
	}
	if got == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("reading field %q of work item type %q in project %s returned nothing", field, witType, project))
		return
	}

	model.ID = types.StringValue(project + "/" + witType + "/" + field)
	model.Name = types.StringValue(witReadString(got.Name))
	model.HelpText = types.StringValue(witReadString(got.HelpText))
	model.AlwaysRequired = types.BoolValue(witReadBool(got.AlwaysRequired))
	model.DefaultValue = types.StringValue(witReadStringify(got.DefaultValue))
	model.AllowedValues = []string{}
	if got.AllowedValues != nil {
		for _, v := range *got.AllowedValues {
			model.AllowedValues = append(model.AllowedValues, witReadStringify(v))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
