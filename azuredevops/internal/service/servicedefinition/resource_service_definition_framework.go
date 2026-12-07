package servicedefinition

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ resource.Resource                = (*serviceDefinitionResource)(nil)
	_ resource.ResourceWithConfigure   = (*serviceDefinitionResource)(nil)
	_ resource.ResourceWithImportState = (*serviceDefinitionResource)(nil)
)

var (
	serviceDefinitionUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	serviceDefinitionTypePattern = regexp.MustCompile(`^[^/\s]+$`)
)

type serviceDefinitionResource struct {
	client *client.AggregatedClient
}

// NewServiceDefinitionResource returns the betterado_service_definition resource.
func NewServiceDefinitionResource() resource.Resource {
	return &serviceDefinitionResource{}
}

func (r *serviceDefinitionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_definition"
}

func serviceDefinitionUUIDValidator() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(serviceDefinitionUUIDPattern, "must be a UUID")}
}

// serviceDefinitionOptionalString is an optional text the server stores as given.
func serviceDefinitionOptionalString(description string, extra ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: description,
		Validators:  append([]validator.String{stringvalidator.LengthAtLeast(1)}, extra...),
	}
}

// serviceDefinitionComputedString is a text the service derives; stable across updates.
func serviceDefinitionComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func (r *serviceDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a service definition of the organization's location service: the record that tells " +
			"clients where a service type lives. The API upserts by service type and identifier. Creating a " +
			"definition that already exists (the platform's own definitions included) is refused; import it instead. " +
			"Destroying the resource deletes the definition.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id, `<service_type>/<identifier>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"service_type": schema.StringAttribute{
				Required:    true,
				Description: "The service type of the definition. Changing it replaces the resource.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(serviceDefinitionTypePattern, "must not be empty, contain `/` or contain white space"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"identifier": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The identifier (a UUID) of the definition. Generated when omitted. " +
					"Changing it replaces the resource.",
				Validators: serviceDefinitionUUIDValidator(),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"display_name":  serviceDefinitionOptionalString("The display name of the definition."),
			"description":   serviceDefinitionOptionalString("The description of the definition."),
			"relative_path": serviceDefinitionOptionalString("The path of the service, relative to what `relative_to_setting` names."),
			"relative_to_setting": serviceDefinitionOptionalString(
				"What `relative_path` is relative to: `context`, `webApplication` or `fullyQualified`.",
				stringvalidator.OneOf(serviceDefinitionRelativeToSettings...),
			),
			"tool_id": serviceDefinitionOptionalString("The id of the tool the service belongs to."),
			"parent_service_type": serviceDefinitionOptionalString(
				"The service type of the parent definition.",
			),
			"parent_identifier": serviceDefinitionOptionalString(
				"The identifier (a UUID) of the parent definition.", serviceDefinitionUUIDValidator()...,
			),
			"service_owner": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The id (a UUID) of the service that owns the definition.",
				Validators:    serviceDefinitionUUIDValidator(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": serviceDefinitionOptionalString(
				"The status of the definition: `assigned`, `active` or `moving`. The service accepts it on write and does not return it, so the value is held from the configuration.",
				stringvalidator.OneOf(serviceDefinitionStatuses...),
			),
			"inherit_level": serviceDefinitionOptionalString(
				"How far the definition is inherited: `none`, `deployment`, `account`, `collection` or `all`. The service accepts it on write and does not return it, so the value is held from the configuration.",
				stringvalidator.OneOf(serviceDefinitionInheritLevels...),
			),
			"location_mappings": schema.ListNestedAttribute{
				Optional:    true,
				Description: "Where the service answers, one entry per access mapping.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"access_mapping_moniker": schema.StringAttribute{
							Required:    true,
							Description: "The moniker of the access mapping, for example `PublicAccessMapping`.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"location": schema.StringAttribute{
							Required:    true,
							Description: "The location (a URL) the service answers on under that access mapping.",
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
			},
			"properties": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Properties of the definition. Values are strings; the service holds each as a typed string.",
			},
			"preview_fault_in": schema.BoolAttribute{
				Optional: true,
				Description: "When set, reads of the definition ask the service to calculate, but not persist, a host " +
					"instance mapping (`previewFaultIn`). It has no effect on what is written.",
			},
			"min_version": serviceDefinitionComputedString("The minimum API version the resource supports, when the service reports one."),
			"max_version": serviceDefinitionComputedString("The maximum API version the resource supports, when the service reports one."),
			"released_version": serviceDefinitionComputedString(
				"The latest released (non-preview) API version of the resource, when the service reports one.",
			),
			"resource_version": schema.Int64Attribute{
				Computed:      true,
				Description:   "The current resource version of the definition, when the service reports one.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *serviceDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *serviceDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !serviceDefinitionKnown(plan.Identifier) {
		plan.Identifier = types.StringValue(uuid.NewString())
	}
	def, diags := serviceDefinitionExpand(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API upserts: without this check a definition that exists (one the
	// platform owns, say) would be overwritten by a create.
	existing, err := serviceDefinitionGet(ctx, r.client, *def.ServiceType, *def.Identifier, types.BoolNull())
	if err != nil {
		resp.Diagnostics.AddError("Checking for an existing service definition", err.Error())
		return
	}
	if existing != nil {
		resp.Diagnostics.AddError("Service definition already exists",
			fmt.Sprintf("A service definition %s already exists. Import it (`terraform import`) rather than create it: creating would overwrite it.",
				serviceDefinitionIDOf(*def.ServiceType, def.Identifier.String())))
		return
	}

	confirmed, err := serviceDefinitionUpsert(ctx, r.client, def, plan.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Creating the service definition", err.Error())
		return
	}
	state, diags := serviceDefinitionFlatten(ctx, confirmed, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *serviceDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior serviceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(prior.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the service definition", fmt.Sprintf("identifier %q is not a UUID: %s", prior.Identifier.ValueString(), err))
		return
	}
	def, err := serviceDefinitionGet(ctx, r.client, prior.ServiceType.ValueString(), identifier, prior.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Reading the service definition", err.Error())
		return
	}
	if def == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state, diags := serviceDefinitionFlatten(ctx, def, prior)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *serviceDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan serviceDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	def, diags := serviceDefinitionExpand(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	confirmed, err := serviceDefinitionUpsert(ctx, r.client, def, plan.PreviewFaultIn)
	if err != nil {
		resp.Diagnostics.AddError("Updating the service definition", err.Error())
		return
	}
	state, diags := serviceDefinitionFlatten(ctx, confirmed, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *serviceDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	identifier, err := uuid.Parse(state.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Deleting the service definition", fmt.Sprintf("identifier %q is not a UUID: %s", state.Identifier.ValueString(), err))
		return
	}
	if err := serviceDefinitionRemove(ctx, r.client, state.ServiceType.ValueString(), identifier); err != nil {
		resp.Diagnostics.AddError("Deleting the service definition", err.Error())
	}
}

func (r *serviceDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	serviceType, identifier, err := serviceDefinitionParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), serviceDefinitionIDOf(serviceType, identifier.String()))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_type"), serviceType)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identifier"), identifier.String())...)
}
