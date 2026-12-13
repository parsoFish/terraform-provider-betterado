package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// endpointAuthorizationDescription describes the computed authorization attribute of every kind.
const endpointAuthorizationDescription = "The authorization scheme of the service endpoint, as a map with the single key `scheme`. Credentials are never part of it."

// resourceSchema is the schema of the kind's resource: the shared attributes,
// then the kind's own, which replace a shared one of the same name.
func (s endpointSpec) resourceSchema() rschema.Schema {
	attrs := map[string]rschema.Attribute{
		attrEndpointID:   s.endpointIDAttribute(),
		attrEndpointProj: s.projectIDAttribute(),
		attrEndpointName: s.nameAttribute(),
		attrEndpointDesc: s.descriptionAttribute(),
		attrEndpointAuth: s.authorizationAttribute(),
	}
	for name, a := range s.Attributes {
		attrs[name] = a
	}
	return rschema.Schema{Description: s.Description, Attributes: attrs, Blocks: s.Blocks}
}

func (s endpointSpec) resourceAttrTypes() map[string]attr.Type {
	return s.resourceSchema().Type().(types.ObjectType).AttrTypes
}

func (s endpointSpec) endpointIDAttribute() rschema.Attribute {
	return rschema.StringAttribute{
		Computed:      true,
		Description:   "The ID of the service endpoint.",
		PlanModifiers: []planmodifier.String{endpointUseStateForUnknown{}},
	}
}

func (s endpointSpec) projectIDAttribute() rschema.Attribute {
	return rschema.StringAttribute{
		Required:      true,
		Description:   "The ID of the project (a UUID, not its name).",
		Validators:    []validator.String{validate.UUIDString()},
		PlanModifiers: []planmodifier.String{endpointRequiresReplace{}},
	}
}

func (s endpointSpec) nameAttribute() rschema.Attribute {
	return rschema.StringAttribute{
		Required:    true,
		Description: "The Service Endpoint name.",
		Validators:  s.Common.NameValidators,
	}
}

func (s endpointSpec) descriptionAttribute() rschema.Attribute {
	return rschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Default:     stringdefault.StaticString(endpointDefaultDS),
		Description: "The Service Endpoint description. Defaults to `Managed by Terraform`.",
		Validators:  s.Common.DescriptionValidators,
	}
}

func (s endpointSpec) authorizationAttribute() rschema.Attribute {
	return rschema.MapAttribute{Computed: true, ElementType: types.StringType, Description: endpointAuthorizationDescription}
}

// dataSchema is the schema of the kind's data source.
func (s endpointSpec) dataSchema() dschema.Schema {
	attrs := map[string]dschema.Attribute{
		attrEndpointProj: dschema.StringAttribute{
			Required:    true,
			Description: "The project ID or project name.",
		},
		attrDataEndpoint: dschema.StringAttribute{
			Optional:    true,
			Validators:  []validator.String{validate.UUIDStringOrEmpty()},
			Computed:    true,
			Description: "The service endpoint ID. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
		},
		attrEndpointName: dschema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The service endpoint name. Exactly one of service_endpoint_id or service_endpoint_name must be set.",
		},
		attrEndpointDesc: dschema.StringAttribute{
			Computed:    true,
			Description: "The Service Endpoint description.",
		},
		attrEndpointAuth: dschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: endpointAuthorizationDescription,
		},
	}
	for name, a := range s.DataAttributes {
		attrs[name] = a
	}
	return dschema.Schema{Description: s.DataDescription, Attributes: attrs}
}

func (s endpointSpec) dataAttrTypes() map[string]attr.Type {
	return s.dataSchema().Type().(types.ObjectType).AttrTypes
}

// ── attribute constructors the kinds share ───────────────────────────────────

// endpointString is an Optional or Required string attribute.
func requiredString(description string, validators ...validator.String) rschema.StringAttribute {
	return rschema.StringAttribute{Required: true, Description: description, Validators: validators}
}

func optionalString(description string, validators ...validator.String) rschema.StringAttribute {
	return rschema.StringAttribute{Optional: true, Description: description, Validators: validators}
}

func requiredSecret(description string, validators ...validator.String) rschema.StringAttribute {
	return rschema.StringAttribute{Required: true, Sensitive: true, Description: description, Validators: validators}
}

func optionalSecret(description string, validators ...validator.String) rschema.StringAttribute {
	return rschema.StringAttribute{Optional: true, Sensitive: true, Description: description, Validators: validators}
}

// computedString is a Computed-only string attribute of a data source.
func dataString(description string) dschema.StringAttribute {
	return dschema.StringAttribute{Computed: true, Description: description}
}

func dataBool(description string) dschema.BoolAttribute {
	return dschema.BoolAttribute{Computed: true, Description: description}
}

// ── plan modifiers ───────────────────────────────────────────────────────────

// endpointRequiresReplace forces a new endpoint when the value changes. It does what the framework's
// stringplanmodifier.RequiresReplace does (a table test holds the two together); it is a plain value so that two
// schemas built from the same specification compare equal.
type endpointRequiresReplace struct{}

func (endpointRequiresReplace) Description(_ context.Context) string {
	return "If the value of this attribute changes, Terraform will destroy and recreate the resource."
}

func (m endpointRequiresReplace) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (endpointRequiresReplace) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Not on create, not on destroy, not when nothing changes.
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

// endpointUseStateForUnknown keeps the prior value of a computed attribute an update does not change. It does
// what the framework's stringplanmodifier.UseStateForUnknown does (a table test holds the two together).
type endpointUseStateForUnknown struct{}

func (endpointUseStateForUnknown) Description(_ context.Context) string {
	return "Once set, the value of this attribute in state will not change."
}

func (m endpointUseStateForUnknown) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (endpointUseStateForUnknown) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Not on create, not when the plan is known, not when the configuration is unknown.
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() || req.ConfigValue.IsUnknown() {
		return
	}
	resp.PlanValue = req.StateValue
}

// nonEmptyValidators rejects an empty string.
func nonEmptyValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}
