package location

// resource_service_definition_framework.go — terraform-plugin-framework
// implementation of betterado_location_service_definition: one entry of the
// organisation's service definition registry (the location service).

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ resource.Resource                = (*ServiceDefinitionResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceDefinitionResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceDefinitionResource)(nil)
)

// ServiceDefinitionResource is the resource for betterado_location_service_definition.
type ServiceDefinitionResource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionResource returns the service definition resource.
func NewServiceDefinitionResource() resource.Resource {
	return &ServiceDefinitionResource{}
}

type serviceDefinitionModel struct {
	ID                types.String `tfsdk:"id"`
	ServiceType       types.String `tfsdk:"service_type"`
	Identifier        types.String `tfsdk:"identifier"`
	DisplayName       types.String `tfsdk:"display_name"`
	Description       types.String `tfsdk:"description"`
	RelativeToSetting types.String `tfsdk:"relative_to_setting"`
	RelativePath      types.String `tfsdk:"relative_path"`
	ToolID            types.String `tfsdk:"tool_id"`
	ServiceOwner      types.String `tfsdk:"service_owner"`
	InheritLevel      types.String `tfsdk:"inherit_level"`
	Status            types.String `tfsdk:"status"`
	ParentServiceType types.String `tfsdk:"parent_service_type"`
	ParentIdentifier  types.String `tfsdk:"parent_identifier"`
	LocationMappings  types.Set    `tfsdk:"location_mappings"`
	Properties        types.Map    `tfsdk:"properties"`
	PreviewFaultIn    types.Bool   `tfsdk:"preview_fault_in"`
	ResourceVersion   types.Int64  `tfsdk:"resource_version"`
	MinVersion        types.String `tfsdk:"min_version"`
	MaxVersion        types.String `tfsdk:"max_version"`
	ReleasedVersion   types.String `tfsdk:"released_version"`
}

func (r *ServiceDefinitionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_location_service_definition"
}

// serviceDefinitionOptionalString is an Optional+Computed string the service
// may default; the planned value of an unconfigured one is kept from state.
func serviceDefinitionOptionalString(desc string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Description:   desc,
		Validators:    validators,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// serviceDefinitionOptionalText is an optional text: as serviceDefinitionOptionalString,
// and never empty (the service holds an unset text as absent).
func serviceDefinitionOptionalText(desc string, validators ...validator.String) schema.StringAttribute {
	return serviceDefinitionOptionalString(desc, append([]validator.String{stringvalidator.LengthAtLeast(1)}, validators...)...)
}

func (r *ServiceDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages one entry of the organisation's service definition registry (the location service): the URL, relative path or access mappings under which a service is reached. " +
			"Platform-owned definitions (those of `git`, `build`, `wit`, ...) must not be managed with this resource: use a custom `service_type` of your own, and use the `betterado_location_service_definitions` data source to read the registry. " +
			"Removing an optional argument from the configuration keeps the value last set; an explicit value is needed to change it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The resource id, `<service_type>/<identifier>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"service_type": schema.StringAttribute{
				Required:      true,
				Description:   "The type of the service, for example `MyService`. It must not be empty or contain `/` or white space. Changing it replaces the definition.",
				Validators:    []validator.String{serviceDefinitionServiceTypeValidator()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"identifier": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The UUID that identifies the definition. Generated when omitted. Changing it replaces the definition.",
				Validators:  []validator.String{serviceDefinitionUUIDValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"display_name": serviceDefinitionOptionalText("The display name of the definition."),
			"description":  serviceDefinitionOptionalText("The description of the definition."),
			"relative_to_setting": serviceDefinitionOptionalText("How `relative_path` and the mapping locations are resolved. One of `context`, `webApplication`, `fullyQualified`.",
				stringvalidator.OneOf(
					string(location.RelativeToSettingValues.Context),
					string(location.RelativeToSettingValues.WebApplication),
					string(location.RelativeToSettingValues.FullyQualified),
				)),
			"relative_path": serviceDefinitionOptionalText("The path of the service, relative to the base given by `relative_to_setting`."),
			"tool_id":       serviceDefinitionOptionalText("The identifier of the tool that owns the definition, for example `Framework`."),
			"service_owner": serviceDefinitionOptionalString("The UUID of the service that owns the definition.", serviceDefinitionUUIDValidator{}),
			"inherit_level": serviceDefinitionOptionalText("The level down to which the definition is inherited. One of `none`, `deployment`, `account`, `collection`, `all`. The service accepts it on write and does not return it, so the value is held from the configuration.",
				stringvalidator.OneOf(
					string(location.InheritLevelValues.None),
					string(location.InheritLevelValues.Deployment),
					string(location.InheritLevelValues.Account),
					string(location.InheritLevelValues.Collection),
					string(location.InheritLevelValues.All),
				)),
			"status": serviceDefinitionOptionalText("The status of the definition. One of `assigned`, `active`, `moving`. The service accepts it on write and does not return it, so the value is held from the configuration.",
				stringvalidator.OneOf(
					string(location.ServiceStatusValues.Assigned),
					string(location.ServiceStatusValues.Active),
					string(location.ServiceStatusValues.Moving),
				)),
			"parent_service_type": serviceDefinitionOptionalText("The service type of the parent definition."),
			"parent_identifier":   serviceDefinitionOptionalString("The UUID of the parent definition.", serviceDefinitionUUIDValidator{}),
			"location_mappings": schema.SetNestedAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The locations of the service, one per access mapping.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"access_mapping_moniker": schema.StringAttribute{
							Required:    true,
							Description: "The moniker of the access mapping, for example `PublicAccessMapping`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"location": schema.StringAttribute{
							Required:    true,
							Description: "The location (URL) of the service under that access mapping.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
			},
			"properties": schema.MapAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "String properties stored with the definition.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"preview_fault_in": schema.BoolAttribute{
				Optional: true,
				Description: "When set, reads of the definition ask the service to calculate, but not persist, a host " +
					"instance mapping (`previewFaultIn`). It has no effect on what is written.",
			},
			"resource_version": schema.Int64Attribute{
				Computed:    true,
				Description: "The resource version the service reports for the definition, when it has one.",
			},
			"min_version": schema.StringAttribute{
				Computed:    true,
				Description: "The minimum API version the service reports for the definition, when it has one.",
			},
			"max_version": schema.StringAttribute{
				Computed:    true,
				Description: "The maximum API version the service reports for the definition, when it has one.",
			},
			"released_version": schema.StringAttribute{
				Computed:    true,
				Description: "The latest released API version the service reports for the definition, when it has one.",
			},
		},
	}
}

func (r *ServiceDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	agg, diags := serviceDefinitionConfigureClient(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = agg
}

func (r *ServiceDefinitionResource) locationClient(diags *diag.Diagnostics, op string) location.Client {
	if r.client == nil || r.client.LocationClient == nil {
		diags.AddError("Client not configured", "betterado_location_service_definition "+op+": provider client not configured")
		return nil
	}
	return r.client.LocationClient
}

func (r *ServiceDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceType, identifier, err := parseServiceDefinitionID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), serviceDefinitionID(serviceType, identifier))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_type"), serviceType)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identifier"), identifier.String())...)
}

func (r *ServiceDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	lc := r.locationClient(&resp.Diagnostics, "Create")
	if lc == nil {
		return
	}
	var plan serviceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier := uuid.New()
	if !plan.Identifier.IsNull() && !plan.Identifier.IsUnknown() {
		parsed, err := uuid.Parse(plan.Identifier.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("identifier"), "Invalid identifier", err.Error())
			return
		}
		identifier = parsed
	}
	serviceType := plan.ServiceType.ValueString()

	// A definition that already exists must be imported, not silently taken over.
	if _, found, err := serviceDefinitionGet(ctx, lc, serviceType, identifier, plan.PreviewFaultIn); err != nil {
		resp.Diagnostics.AddError("Error checking for an existing service definition", err.Error())
		return
	} else if found {
		resp.Diagnostics.AddError("Service definition already exists",
			fmt.Sprintf("a service definition %s already exists: import it with `terraform import` or use another identifier", serviceDefinitionID(serviceType, identifier)))
		return
	}

	state, ok := r.write(ctx, lc, &plan, identifier, nil, &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ServiceDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	lc := r.locationClient(&resp.Diagnostics, "Read")
	if lc == nil {
		return
	}
	var state serviceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(state.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identifier in state", err.Error())
		return
	}
	def, found, err := serviceDefinitionGet(ctx, lc, state.ServiceType.ValueString(), identifier, state.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service definition", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	next, diags := serviceDefinitionFlatten(ctx, def, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

func (r *ServiceDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	lc := r.locationClient(&resp.Diagnostics, "Update")
	if lc == nil {
		return
	}
	var plan, prior serviceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(plan.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identifier", err.Error())
		return
	}
	state, ok := r.write(ctx, lc, &plan, identifier, &prior, &resp.Diagnostics)
	if !ok {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ServiceDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	lc := r.locationClient(&resp.Diagnostics, "Delete")
	if lc == nil {
		return
	}
	var state serviceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(state.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid identifier in state", err.Error())
		return
	}
	serviceType := state.ServiceType.ValueString()
	err = lc.DeleteServiceDefinition(ctx, location.DeleteServiceDefinitionArgs{ServiceType: &serviceType, Identifier: &identifier})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting service definition", err.Error())
		return
	}
	// The registry is eventually consistent: wait until it stops serving the
	// definition so a stale read cannot bring it back.
	err = utils.RetryOnCondition(ctx, serviceDefinitionSettleTimeout, func() error {
		_, found, getErr := serviceDefinitionGet(ctx, lc, serviceType, identifier, state.PreviewFaultIn)
		if getErr != nil {
			return getErr
		}
		if found {
			return errServiceDefinitionStale
		}
		return nil
	}, func(e error) bool { return errors.Is(e, errServiceDefinitionStale) })
	if err != nil {
		resp.Diagnostics.AddError("Service definition still served after delete", err.Error())
	}
}

// write sends the planned definition (the mappings dropped since prior are
// removed) and returns the state built from what the service then serves.
func (r *ServiceDefinitionResource) write(ctx context.Context, lc location.Client, plan *serviceDefinitionModel, identifier uuid.UUID, prior *serviceDefinitionModel, diags *diag.Diagnostics) (*serviceDefinitionModel, bool) {
	mappings, properties, removed, err := serviceDefinitionPlanParts(ctx, plan, prior)
	if err != nil {
		diags.AddError("Invalid service definition configuration", err.Error())
		return nil, false
	}
	body := serviceDefinitionWriteBody(plan, identifier, mappings, removed, properties)
	if err := serviceDefinitionPatch(ctx, lc, body); err != nil {
		diags.AddError("Error writing service definition", err.Error())
		return nil, false
	}
	def, err := serviceDefinitionSettle(ctx, lc, plan.ServiceType.ValueString(), identifier, plan.PreviewFaultIn, func(got *location.ServiceDefinition) bool {
		return serviceDefinitionReflects(plan, mappings, properties, got)
	})
	if err != nil {
		diags.AddError("Service definition not visible after write", err.Error())
		return nil, false
	}
	next, flattenDiags := serviceDefinitionFlatten(ctx, def, plan)
	diags.Append(flattenDiags...)
	if flattenDiags.HasError() {
		return nil, false
	}
	return next, true
}

// serviceDefinitionPlanParts extracts the mappings and properties of the plan
// and the monikers that prior had and the plan no longer has.
func serviceDefinitionPlanParts(ctx context.Context, plan, prior *serviceDefinitionModel) ([]serviceDefinitionMappingModel, map[string]string, []string, error) {
	var mappings []serviceDefinitionMappingModel
	if !plan.LocationMappings.IsNull() && !plan.LocationMappings.IsUnknown() {
		if d := plan.LocationMappings.ElementsAs(ctx, &mappings, false); d.HasError() {
			return nil, nil, nil, fmt.Errorf("reading location_mappings: %s", d.Errors()[0].Detail())
		}
	}
	properties := map[string]string{}
	if !plan.Properties.IsNull() && !plan.Properties.IsUnknown() {
		if d := plan.Properties.ElementsAs(ctx, &properties, false); d.HasError() {
			return nil, nil, nil, fmt.Errorf("reading properties: %s", d.Errors()[0].Detail())
		}
	}
	planned := map[string]bool{}
	for _, m := range mappings {
		planned[m.AccessMappingMoniker.ValueString()] = true
	}
	var removed []string
	if prior != nil && !prior.LocationMappings.IsNull() && !prior.LocationMappings.IsUnknown() && !plan.LocationMappings.IsUnknown() {
		var before []serviceDefinitionMappingModel
		if d := prior.LocationMappings.ElementsAs(ctx, &before, false); d.HasError() {
			return nil, nil, nil, fmt.Errorf("reading prior location_mappings: %s", d.Errors()[0].Detail())
		}
		for _, m := range before {
			if !planned[m.AccessMappingMoniker.ValueString()] {
				removed = append(removed, m.AccessMappingMoniker.ValueString())
			}
		}
	}
	return mappings, properties, removed, nil
}

// serviceDefinitionReflects reports whether the served definition carries what
// was written: every planned scalar, every planned mapping and property.
func serviceDefinitionReflects(plan *serviceDefinitionModel, mappings []serviceDefinitionMappingModel, properties map[string]string, got *location.ServiceDefinition) bool {
	same := func(want types.String, have *string) bool {
		if want.IsNull() || want.IsUnknown() {
			return true
		}
		return have != nil && *have == want.ValueString()
	}
	if !same(plan.DisplayName, got.DisplayName) || !same(plan.Description, got.Description) || !same(plan.RelativePath, got.RelativePath) || !same(plan.ToolID, got.ToolId) {
		return false
	}
	if !plan.RelativeToSetting.IsNull() && !plan.RelativeToSetting.IsUnknown() {
		if got.RelativeToSetting == nil || string(*got.RelativeToSetting) != plan.RelativeToSetting.ValueString() {
			return false
		}
	}
	served := map[string]string{}
	if got.LocationMappings != nil {
		for _, m := range *got.LocationMappings {
			if m.AccessMappingMoniker != nil && m.Location != nil {
				served[*m.AccessMappingMoniker] = *m.Location
			}
		}
	}
	for _, m := range mappings {
		if served[m.AccessMappingMoniker.ValueString()] != m.Location.ValueString() {
			return false
		}
	}
	servedProps := serviceDefinitionProperties(got.Properties)
	for key, value := range properties {
		if have, ok := servedProps[key]; !ok || have != value {
			return false
		}
	}
	return true
}

// serviceDefinitionFlatten builds the Terraform state from a served definition.
// prior (the plan, the state, or nil for a listing) supplies what the service
// accepts on write and never serves: status and inherit_level, and the
// preview_fault_in option, which is configuration.
func serviceDefinitionFlatten(ctx context.Context, def *location.ServiceDefinition, prior *serviceDefinitionModel) (*serviceDefinitionModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	mappingValues := make([]attr.Value, 0)
	for _, m := range serviceDefinitionMappings(def) {
		obj, d := types.ObjectValue(serviceDefinitionMappingTypes, map[string]attr.Value{
			"access_mapping_moniker": m.AccessMappingMoniker,
			"location":               m.Location,
		})
		diags.Append(d...)
		mappingValues = append(mappingValues, obj)
	}
	mappingSet, d := types.SetValue(types.ObjectType{AttrTypes: serviceDefinitionMappingTypes}, mappingValues)
	diags.Append(d...)
	props, d := types.MapValueFrom(ctx, types.StringType, serviceDefinitionProperties(def.Properties))
	diags.Append(d...)

	serviceType := ""
	if def.ServiceType != nil {
		serviceType = *def.ServiceType
	}
	model := &serviceDefinitionModel{
		ID:                types.StringValue(serviceDefinitionID(serviceType, *def.Identifier)),
		ServiceType:       types.StringValue(serviceType),
		Identifier:        types.StringValue(def.Identifier.String()),
		DisplayName:       serviceDefinitionString(def.DisplayName),
		Description:       serviceDefinitionString(def.Description),
		RelativePath:      serviceDefinitionString(def.RelativePath),
		ToolID:            serviceDefinitionString(def.ToolId),
		ServiceOwner:      serviceDefinitionUUID(def.ServiceOwner),
		ParentServiceType: serviceDefinitionString(def.ParentServiceType),
		ParentIdentifier:  serviceDefinitionUUID(def.ParentIdentifier),
		RelativeToSetting: types.StringNull(),
		InheritLevel:      types.StringNull(),
		Status:            types.StringNull(),
		PreviewFaultIn:    types.BoolNull(),
		ResourceVersion:   types.Int64Null(),
		LocationMappings:  mappingSet,
		Properties:        props,
		MinVersion:        serviceDefinitionString(def.MinVersion),
		MaxVersion:        serviceDefinitionString(def.MaxVersion),
		ReleasedVersion:   serviceDefinitionString(def.ReleasedVersion),
	}
	if def.RelativeToSetting != nil {
		model.RelativeToSetting = types.StringValue(string(*def.RelativeToSetting))
	}
	if prior != nil {
		// The service does not serve these two: they are held from prior.
		model.Status = serviceDefinitionHeld(prior.Status)
		model.InheritLevel = serviceDefinitionHeld(prior.InheritLevel)
		if !prior.PreviewFaultIn.IsUnknown() {
			model.PreviewFaultIn = prior.PreviewFaultIn
		}
	}
	if def.InheritLevel != nil {
		model.InheritLevel = types.StringValue(string(*def.InheritLevel))
	}
	if def.Status != nil {
		model.Status = types.StringValue(string(*def.Status))
	}
	if def.ResourceVersion != nil {
		model.ResourceVersion = types.Int64Value(int64(*def.ResourceVersion))
	}
	return model, diags
}

// serviceDefinitionHeld is the value held from the plan or the prior state for
// an attribute the service never serves: null when none is known.
func serviceDefinitionHeld(v types.String) types.String {
	if v.IsUnknown() {
		return types.StringNull()
	}
	return v
}
