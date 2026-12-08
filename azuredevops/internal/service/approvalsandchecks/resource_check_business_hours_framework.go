package approvalsandchecks

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ resource.Resource                = (*BusinessHoursResource)(nil)
	_ resource.ResourceWithConfigure   = (*BusinessHoursResource)(nil)
	_ resource.ResourceWithImportState = (*BusinessHoursResource)(nil)
)

// validTimezoneIds is the list of time zones provider 2.0.2 accepted.
var validTimezoneIds = []string{
	"AUS Central Standard Time", "AUS Eastern Standard Time", "Afghanistan Standard Time",
	"Alaskan Standard Time", "Aleutian Standard Time", "Altai Standard Time",
	"Arab Standard Time", "Arabian Standard Time", "Arabic Standard Time",
	"Argentina Standard Time", "Astrakhan Standard Time", "Atlantic Standard Time",
	"Aus Central W. Standard Time", "Azerbaijan Standard Time", "Azores Standard Time",
	"Bahia Standard Time", "Bangladesh Standard Time", "Belarus Standard Time",
	"Bougainville Standard Time", "Canada Central Standard Time", "Cape Verde Standard Time",
	"Caucasus Standard Time", "Cen. Australia Standard Time", "Central America Standard Time",
	"Central Asia Standard Time", "Central Brazilian Standard Time", "Central Europe Standard Time",
	"Central European Standard Time", "Central Pacific Standard Time",
	"Central Standard Time (Mexico)", "Central Standard Time", "Chatham Islands Standard Time",
	"China Standard Time", "Cuba Standard Time", "Dateline Standard Time",
	"E. Africa Standard Time", "E. Australia Standard Time", "E. Europe Standard Time",
	"E. South America Standard Time", "Easter Island Standard Time",
	"Eastern Standard Time (Mexico)", "Eastern Standard Time", "Egypt Standard Time",
	"Ekaterinburg Standard Time", "FLE Standard Time", "Fiji Standard Time",
	"GMT Standard Time", "GTB Standard Time", "Georgian Standard Time",
	"Greenland Standard Time", "Greenwich Standard Time", "Haiti Standard Time",
	"Hawaiian Standard Time", "India Standard Time", "Iran Standard Time",
	"Israel Standard Time", "Jordan Standard Time", "Kaliningrad Standard Time",
	"Kamchatka Standard Time", "Korea Standard Time", "Libya Standard Time",
	"Line Islands Standard Time", "Lord Howe Standard Time", "Magadan Standard Time",
	"Magallanes Standard Time", "Marquesas Standard Time", "Mauritius Standard Time",
	"Mid-Atlantic Standard Time", "Middle East Standard Time", "Montevideo Standard Time",
	"Morocco Standard Time", "Mountain Standard Time (Mexico)", "Mountain Standard Time",
	"Myanmar Standard Time", "N. Central Asia Standard Time", "Namibia Standard Time",
	"Nepal Standard Time", "New Zealand Standard Time", "Newfoundland Standard Time",
	"Norfolk Standard Time", "North Asia East Standard Time", "North Asia Standard Time",
	"North Korea Standard Time", "Omsk Standard Time", "Pacific SA Standard Time",
	"Pacific Standard Time (Mexico)", "Pacific Standard Time", "Pakistan Standard Time",
	"Paraguay Standard Time", "Qyzylorda Standard Time", "Romance Standard Time",
	"Russia Time Zone 10", "Russia Time Zone 11", "Russia Time Zone 3",
	"Russian Standard Time", "SA Eastern Standard Time", "SA Pacific Standard Time",
	"SA Western Standard Time", "SE Asia Standard Time", "Saint Pierre Standard Time",
	"Sakhalin Standard Time", "Samoa Standard Time", "Sao Tome Standard Time",
	"Saratov Standard Time", "Singapore Standard Time", "South Africa Standard Time",
	"South Sudan Standard Time", "Sri Lanka Standard Time", "Sudan Standard Time",
	"Syria Standard Time", "Taipei Standard Time", "Tasmania Standard Time",
	"Tocantins Standard Time", "Tokyo Standard Time", "Tomsk Standard Time",
	"Tonga Standard Time", "Transbaikal Standard Time", "Turkey Standard Time",
	"Turks And Caicos Standard Time", "US Eastern Standard Time", "US Mountain Standard Time",
	"UTC", "UTC+12", "UTC+13", "UTC-02", "UTC-08", "UTC-09", "UTC-11",
	"Ulaanbaatar Standard Time", "Venezuela Standard Time", "Vladivostok Standard Time",
	"Volgograd Standard Time", "W. Australia Standard Time", "W. Central Africa Standard Time",
	"W. Europe Standard Time", "W. Mongolia Standard Time", "West Asia Standard Time",
	"West Bank Standard Time", "West Pacific Standard Time", "Yakutsk Standard Time",
	"Yukon Standard Time",
}

type BusinessHoursResource struct {
	client *client.AggregatedClient
}

func NewBusinessHoursResource() resource.Resource {
	return &BusinessHoursResource{}
}

func (r *BusinessHoursResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_check_business_hours"
}

func (r *BusinessHoursResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// businessHoursTimeRegexp validates 24-hour HH:MM with range checks (the pattern of provider 2.0.2: ^(0[0-9]|1[0-9]|2[0-3]):[0-5][0-9]$).
var businessHoursTimeRegexp = regexp.MustCompile(`^(0[0-9]|1[0-9]|2[0-3]):[0-5][0-9]$`)

func (r *BusinessHoursResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_id": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.RegexMatches(businessHoursNotBlankPattern, "must not be blank")},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_type": schema.StringAttribute{
				Required:      true,
				Validators:    []validator.String{stringvalidator.OneOf(businessHoursTargetTypes...)},
				PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			},
			"target_resource_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the resource the check is attached to, as the service reports it.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"check_type_name": schema.StringAttribute{
				Computed:      true,
				Description:   "The name of the check type the service assigned to the configuration.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"display_name": schema.StringAttribute{
				Optional:   true,
				Computed:   true,
				Default:    staticCheckString("Managed by Terraform"),
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"time_zone": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.OneOf(validTimezoneIds...),
				},
			},
			"start_time": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						businessHoursTimeRegexp,
						"must be a 24-hour time with leading zeros and valid range, e.g. 09:00 (hours 00-23, minutes 00-59)",
					),
				},
			},
			"end_time": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						businessHoursTimeRegexp,
						"must be a 24-hour time with leading zeros and valid range, e.g. 18:00 (hours 00-23, minutes 00-59)",
					),
				},
			},
			"monday":    schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"tuesday":   schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"wednesday": schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"thursday":  schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"friday":    schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"saturday":  schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"sunday":    schema.BoolAttribute{Optional: true, Computed: true, Default: staticCheckBool(false)},
			"linked_variable_group": schema.StringAttribute{
				Optional:    true,
				Description: "The name of a variable group whose variables are available to the check.",
			},
			"retry_interval": schema.Int64Attribute{
				Optional:    true,
				Description: "The time, in minutes, between evaluations of the check.",
			},
			"timeout": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Validators:    []validator.Int64{int64validator.Between(1, businessHoursTimeoutMax)},
				PlanModifiers: []planmodifier.Int64{checkUseStateForUnknownInt64Val()},
			},
			"version": schema.Int64Attribute{
				Computed:      true,
				PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that configured the check.",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The time the check was configured (RFC 3339, UTC).",
				PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the check.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the check was last modified (RFC 3339, UTC).",
			},
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "An error or warning the service reports against the check configuration; null when there is none.",
				Attributes: map[string]schema.Attribute{
					"type":             schema.StringAttribute{Computed: true, Description: "The severity of the issue: `error` or `warning`."},
					"message":          schema.StringAttribute{Computed: true, Description: "A description of the issue."},
					"detailed_message": schema.StringAttribute{Computed: true, Description: "A more detailed description of the issue."},
				},
			},
		},
	}
}

func (r *BusinessHoursResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model businessHoursModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	check := expandBusinessHoursFW(&model)
	created, err := r.client.PipelinesChecksClientExtras.AddCheckConfiguration(r.client.Ctx, pipelineschecksextras.AddCheckConfigurationArgs{
		Project: converter.String(model.ProjectID.ValueString()), Configuration: check,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating business hours check", err.Error())
		return
	}
	resp.Diagnostics.Append(r.stateAfterWrite(ctx, &model, created, 1)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *BusinessHoursResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model businessHoursModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.readIntoModel(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if model.ID.IsNull() || model.ID.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *BusinessHoursResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan businessHoursModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state businessHoursModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Version = state.Version
	check := expandBusinessHoursFW(&plan)
	updated, err := r.client.PipelinesChecksClientExtras.UpdateCheckConfiguration(r.client.Ctx, pipelineschecksextras.UpdateCheckConfigurationArgs{
		Project: converter.String(plan.ProjectID.ValueString()), Configuration: check, Id: check.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating business hours check", err.Error())
		return
	}
	resp.Diagnostics.Append(r.stateAfterWrite(ctx, &plan, updated, int(state.Version.ValueInt64())+1)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BusinessHoursResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model businessHoursModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid check ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()
	if err := r.client.PipelinesChecksClientExtras.DeleteCheckConfiguration(r.client.Ctx, pipelineschecksextras.DeleteCheckConfigurationArgs{
		Project: &projectID, Id: &id,
	}); err != nil {
		// Already gone (removed outside Terraform): the destroy has nothing left to do.
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting business hours check", err.Error())
	}
}

func (r *BusinessHoursResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importCheckState(ctx, req, resp)
}

// stateAfterWrite builds the model from the configuration the write returned (or, when that
// is incomplete, from a read that reflects the write; see businessHoursAfterWrite).
func (r *BusinessHoursResource) stateAfterWrite(ctx context.Context, model *businessHoursModel, written *pipelineschecksextras.CheckConfiguration, minVersion int) diag.Diagnostics {
	var diags diag.Diagnostics
	check, err := businessHoursAfterWrite(ctx, r.client, model.ProjectID.ValueString(), written, minVersion)
	if err != nil {
		diags.AddError("Error reading business hours check after the write", err.Error())
		return diags
	}
	if err := flattenBusinessHoursFW(model, check); err != nil {
		diags.AddError("Error flattening business hours check", err.Error())
	}
	return diags
}

func (r *BusinessHoursResource) readIntoModel(_ context.Context, model *businessHoursModel) diag.Diagnostics {
	var diags diag.Diagnostics
	id, err := strconv.Atoi(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid check ID", err.Error())
		return diags
	}
	check, notFound, err := readCheckFromAPI(r.client, model.ProjectID.ValueString(), id)
	if err != nil {
		diags.AddError("Error reading business hours check", err.Error())
		return diags
	}
	if notFound {
		model.ID = types.StringNull()
		return diags
	}
	if err := flattenBusinessHoursFW(model, check); err != nil {
		diags.AddError("Error flattening business hours check", err.Error())
	}
	return diags
}
