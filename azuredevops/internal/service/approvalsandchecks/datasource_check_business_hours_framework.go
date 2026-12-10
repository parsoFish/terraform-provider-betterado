package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource                   = (*BusinessHoursDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*BusinessHoursDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*BusinessHoursDataSource)(nil)
)

// BusinessHoursDataSource reads an existing business hours check, by its id or by the
// resource it is attached to.
type BusinessHoursDataSource struct {
	client *client.AggregatedClient
}

func NewBusinessHoursDataSource() datasource.DataSource {
	return &BusinessHoursDataSource{}
}

func (d *BusinessHoursDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_business_hours"
}

func (d *BusinessHoursDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *BusinessHoursDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedDay := func(day string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: "Whether the check's business hours include " + day + "."}
	}
	resp.Schema = schema.Schema{
		Description: "Reads a business hours check, by its id or by the resource it is attached to.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project the check belongs to.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the check configuration. Set it, or set `target_resource_id` and `target_resource_type`.",
			},
			"target_resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the resource the check is attached to. Set with `target_resource_type` to find the check when its id is not known.",
				Validators:  []validator.String{stringvalidator.RegexMatches(businessHoursNotBlankPattern, "must not be blank")},
			},
			"target_resource_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource the check is attached to: one of `endpoint`, `environment`, `queue`, `repository`, `securefile`, `variablegroup`.",
				Validators:  []validator.String{stringvalidator.OneOf(businessHoursTargetTypes...)},
			},
			"target_resource_name":  computedString("The display name of the resource the check is attached to."),
			"check_type_name":       computedString("The name of the check type."),
			"display_name":          computedString("The display name of the check."),
			"time_zone":             computedString("The time zone the business hours are expressed in."),
			"start_time":            computedString("The time the business hours start, as 24-hour `HH:MM`."),
			"end_time":              computedString("The time the business hours end, as 24-hour `HH:MM`."),
			"monday":                computedDay("Monday"),
			"tuesday":               computedDay("Tuesday"),
			"wednesday":             computedDay("Wednesday"),
			"thursday":              computedDay("Thursday"),
			"friday":                computedDay("Friday"),
			"saturday":              computedDay("Saturday"),
			"sunday":                computedDay("Sunday"),
			"linked_variable_group": computedString("The name of the variable group linked to the check."),
			"retry_interval":        schema.Int64Attribute{Computed: true, Description: "The time, in minutes, between evaluations."},
			"timeout":               schema.Int64Attribute{Computed: true, Description: "The timeout of the check, in minutes."},
			"version":               schema.Int64Attribute{Computed: true, Description: "The version of the check configuration."},
			"created_by":            computedString("The display name of the identity that configured the check."),
			"created_on":            computedString("The time the check was configured (RFC 3339, UTC)."),
			"modified_by":           computedString("The display name of the identity that last modified the check."),
			"modified_on":           computedString("The time the check was last modified (RFC 3339, UTC)."),
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "An error or warning the service reports against the check; null when there is none.",
				Attributes: map[string]schema.Attribute{
					"type":             computedString("The severity: `error` or `warning`."),
					"message":          computedString("A description of the issue."),
					"detailed_message": computedString("A more detailed description of the issue."),
				},
			},
		},
	}
}

// ValidateConfig requires either the check id, or the resource the check is attached to
// (its id and type together), and not both.
func (d *BusinessHoursDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var id, targetID, targetType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_id"), &targetID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_type"), &targetType)...)
	if resp.Diagnostics.HasError() || id.IsUnknown() || targetID.IsUnknown() || targetType.IsUnknown() {
		return
	}
	switch {
	case !id.IsNull() && (!targetID.IsNull() || !targetType.IsNull()):
		resp.Diagnostics.AddAttributeError(path.Root("id"), "Conflicting arguments",
			"Set either id, or target_resource_id with target_resource_type, not both.")
	case id.IsNull() && (targetID.IsNull() || targetType.IsNull()):
		resp.Diagnostics.AddError("Missing arguments",
			"Set either id, or both target_resource_id and target_resource_type.")
	}
}

func (d *BusinessHoursDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model businessHoursModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, err := d.find(ctx, &model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading business hours check", err.Error())
		return
	}
	if err := flattenBusinessHoursFW(&model, check); err != nil {
		resp.Diagnostics.AddError("Error flattening business hours check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// find returns the check the configuration names.
func (d *BusinessHoursDataSource) find(ctx context.Context, model *businessHoursModel) (*pipelineschecksextras.CheckConfiguration, error) {
	projectID := model.ProjectID.ValueString()
	if !model.ID.IsNull() {
		id, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("id must be an integer, got %q", model.ID.ValueString())
		}
		check, notFound, err := readCheckFromAPI(ctx, d.client, projectID, id)
		if err != nil {
			return nil, err
		}
		if notFound {
			return nil, fmt.Errorf("check configuration %d not found in project %s", id, projectID)
		}
		if !businessHoursIsBusinessHours(check) {
			return nil, fmt.Errorf("check configuration %d is not a business hours check", id)
		}
		return check, nil
	}

	targetID, targetType := model.TargetResourceID.ValueString(), model.TargetResourceType.ValueString()
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project:      converter.String(projectID),
		ResourceType: converter.String(targetType),
		ResourceId:   converter.String(targetID),
		Expand:       converter.ToPtr(pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings),
	})
	if err != nil {
		return nil, err
	}
	var matches []pipelineschecksextras.CheckConfiguration
	if checks != nil {
		for _, c := range *checks {
			if businessHoursIsBusinessHours(&c) {
				matches = append(matches, c)
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no business hours check found on %s %s in project %s", targetType, targetID, projectID)
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d business hours checks found on %s %s in project %s; set id to pick one", len(matches), targetType, targetID, projectID)
	}
}

// businessHoursIsBusinessHours reports whether a check configuration is a business hours
// check: a task check whose definition is the business hours task.
func businessHoursIsBusinessHours(check *pipelineschecksextras.CheckConfiguration) bool {
	if check == nil || check.Settings == nil {
		return false
	}
	settings, err := settingsAsMap(check.Settings)
	if err != nil {
		return false
	}
	defRef, ok := settings["definitionRef"].(map[string]interface{})
	if !ok {
		return false
	}
	id, ok := defRef["id"].(string)
	return ok && strings.EqualFold(id, evaluateBusinessHoursDefId)
}
