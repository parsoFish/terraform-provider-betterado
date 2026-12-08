package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// ── plan modifier helpers ─────────────────────────────────────────────────────

type seAzureRMRequiresReplaceModifier struct{}

func seAzureRMRequiresReplace() planmodifier.String { return seAzureRMRequiresReplaceModifier{} }
func (m seAzureRMRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seAzureRMRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seAzureRMRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seAzureRMUseStateForUnknownModifier struct{}

func seAzureRMUseStateForUnknown() planmodifier.String { return seAzureRMUseStateForUnknownModifier{} }

func (m seAzureRMUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seAzureRMUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seAzureRMUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// ── default helpers ───────────────────────────────────────────────────────────

type seAzureRMStringDefault struct{ value string }

func seAzureRMDefaultString(v string) defaults.String { return seAzureRMStringDefault{v} }
func (d seAzureRMStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seAzureRMStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seAzureRMStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

type seAzureRMBoolDefault struct{ value bool }

func seAzureRMDefaultBool(v bool) defaults.Bool { return seAzureRMBoolDefault{v} }
func (d seAzureRMBoolDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d seAzureRMBoolDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %v", d.value)
}

func (d seAzureRMBoolDefault) DefaultBool(_ context.Context, _ defaults.BoolRequest, resp *defaults.BoolResponse) {
	resp.PlanValue = types.BoolValue(d.value)
}

func (r *ServiceEndpointAzureRMResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure RM service endpoint within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					seAzureRMUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project (a UUID, not its name).",
				Validators:  []validator.String{validate.UUIDString()},
				PlanModifiers: []planmodifier.String{
					seAzureRMRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The service endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString("Managed by Terraform"),
				Description: "The service endpoint description.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
			},
			"azurerm_spn_tenantid": schema.StringAttribute{
				Required:    true,
				Description: "The service principal tenant id which should be used.",
			},
			"azurerm_subscription_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure subscription Id which should be used.",
			},
			"azurerm_subscription_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure subscription name which should be used.",
			},
			"azurerm_management_group_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure managementGroup Id which should be used.",
			},
			"azurerm_management_group_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure managementGroup name which should be used.",
			},
			"resource_group": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "Scope Resource Group",
				PlanModifiers: []planmodifier.String{
					seAzureRMRequiresReplace(),
				},
			},
			"environment": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString("AzureCloud"),
				Description: "Environment (Azure Cloud type)",
				PlanModifiers: []planmodifier.String{
					seAzureRMRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf("AzureCloud", "AzureChinaCloud", "AzureUSGovernment", "AzureGermanCloud", "AzureStack"),
				},
			},
			"service_endpoint_authentication_scheme": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString("ServicePrincipal"),
				Description: "The AzureRM Service Endpoint Authentication Scheme: `WorkloadIdentityFederation`, `ManagedServiceIdentity`, `ServicePrincipal` or `PublishProfile`.",
				PlanModifiers: []planmodifier.String{
					seAzureRMRequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf("WorkloadIdentityFederation", "ManagedServiceIdentity", "ServicePrincipal", "PublishProfile"),
				},
			},
			"server_url": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "A URL to the server for AzureStack environments.",
				PlanModifiers: []planmodifier.String{
					seAzureRMRequiresReplace(),
					seAzureRMUseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https?://`),
						"must be a valid URL beginning with http:// or https://",
					),
				},
			},
			"workload_identity_federation_issuer": schema.StringAttribute{
				Computed:    true,
				Description: "The issuer of the workload identity federation service principal.",
				PlanModifiers: []planmodifier.String{
					seAzureRMUseStateForUnknown(),
				},
			},
			"workload_identity_federation_subject": schema.StringAttribute{
				Computed:    true,
				Description: "The subject of the workload identity federation service principal.",
				PlanModifiers: []planmodifier.String{
					seAzureRMUseStateForUnknown(),
				},
			},
			"azurerm_ml_workspace_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure Machine Learning workspace name; scopes the service endpoint to that workspace. Requires `azurerm_ml_workspace_location`, `azurerm_subscription_id` and `resource_group`.",
			},
			"azurerm_ml_workspace_location": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureRMDefaultString(""),
				Description: "The Azure Machine Learning workspace location. Requires `azurerm_ml_workspace_name`.",
			},
			"publish_profile": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The publish profile document (XML), used and required when `service_endpoint_authentication_scheme` is `PublishProfile`. The service never returns it.",
			},
			"role": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The RBAC role assigned to the service principal that Azure DevOps creates automatically (a service principal or workload identity federation endpoint without a `credentials` block).",
			},
			"access_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The on-behalf-of access token used to create the service principal automatically, or to fetch the publish profile. The service never returns it.",
			},
			"access_token_fetching_method": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How the access token is fetched. Sent together with `access_token`.",
			},
			"obo_authorization": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Marks the connection as created on behalf of the signed-in user (`data.oboAuthorization`).",
			},
			"app_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal's associated application.",
			},
			"spn_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal.",
			},
			"az_spn_role_assignment_id": schema.StringAttribute{
				Computed:    true,
				Description: "The service principal role assignment ID.",
			},
			"az_spn_role_permissions": schema.StringAttribute{
				Computed:    true,
				Description: "The permissions of the service principal role assignment.",
			},
			"resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The Azure resource identifier of the scope. Required when `service_endpoint_authentication_scheme` is `PublishProfile` (the resource the publish profile belongs to); otherwise set by the service.",
			},
			"identity_type": schema.StringAttribute{
				Computed:    true,
				Description: "The identity type the service reports for the connection, for example `AppRegistrationManual`.",
			},
			"scope_level": schema.StringAttribute{
				Computed:    true,
				Description: "The scope level the service reports for the connection: `Subscription`, `ManagementGroup` or `AzureMLWorkspace`.",
			},
			"creation_mode": schema.StringAttribute{
				Computed:    true,
				Description: "How the connection was created: `Manual` (with `credentials`) or `Automatic`.",
			},
			"is_draft": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service reports the connection as a draft.",
			},
			"revert_scheme_deadline": schema.StringAttribute{
				Computed:    true,
				Description: "The ISO 8601 time until which the connection can be converted back to its original authentication scheme, when the service sets one.",
			},
			"workload_identity_federation_issuer_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the workload identity federation issuer.",
			},
			"service_principal_id": schema.StringAttribute{
				Computed:    true,
				Description: "The service principal ID.",
				// No UseStateForUnknown here — ModifyPlan sets this from credentials
				// or state as appropriate, ensuring idempotency on re-plan and correct
				// value propagation on update.
			},
		},
		Blocks: map[string]schema.Block{
			"credentials": schema.ListNestedBlock{
				Description: "Service principal credentials.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"serviceprincipalid": schema.StringAttribute{
							Required:    true,
							Description: "The service principal id which should be used.",
							Validators: []validator.String{
								stringvalidator.LengthAtLeast(1),
							},
						},
						"serviceprincipalkey": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     seAzureRMDefaultString(""),
							Description: "The service principal key.",
						},
						"serviceprincipalcertificate": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     seAzureRMDefaultString(""),
							Description: "The service principal certificate.",
						},
					},
				},
			},
			"features": schema.ListNestedBlock{
				Description: "Feature flags.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"validate": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     seAzureRMDefaultBool(false),
							Description: "Whether or not to validate connection with Azure after create or update operations.",
						},
					},
				},
			},
		},
	}
}
