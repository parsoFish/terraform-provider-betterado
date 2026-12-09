package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewServiceEndpointAzureRMResource returns the betterado_serviceendpoint_azurerm resource.
func NewServiceEndpointAzureRMResource() resource.Resource {
	return newEndpointResource(serviceEndpointAzureRMSpec())
}

// NewServiceEndpointAzureRMDataSource returns the betterado_serviceendpoint_azurerm data source.
func NewServiceEndpointAzureRMDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAzureRMSpec())
}

func serviceEndpointAzureRMSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "azurerm",
		EndpointType:    "azurerm",
		Description:     "Manages an Azure RM service endpoint within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Azure RM service endpoint.",
		Common:          endpointCommon{},
		Style: endpointStyle{
			NoIDDetail:           "the service returned no endpoint ID",
			UpdateNoResultDetail: "the service returned no endpoint",
			WriteStateSummary:    "Error reading service endpoint response",
			ProviderDataSummary:  "Unexpected provider data type",
			DataLegacyLookup:     true, DataNoValidators: true, DataFillsEverything: true, DataNoAuthorization: true,
		},
		Attributes: map[string]rschema.Attribute{
			"id": rschema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"project_id": rschema.StringAttribute{
				Required:    true,
				Description: "The ID of the project (a UUID, not its name).",
				Validators:  []validator.String{validate.UUIDString()},
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"service_endpoint_name": rschema.StringAttribute{
				Required:    true,
				Description: "The service endpoint name.",
			},
			"description": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("Managed by Terraform"),
				Description: "The service endpoint description.",
			},
			"authorization": rschema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
			},
			"azurerm_spn_tenantid": rschema.StringAttribute{
				Required:    true,
				Description: "The service principal tenant id which should be used.",
			},
			"azurerm_subscription_id": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure subscription Id which should be used.",
			},
			"azurerm_subscription_name": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure subscription name which should be used.",
			},
			"azurerm_management_group_id": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure managementGroup Id which should be used.",
			},
			"azurerm_management_group_name": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure managementGroup name which should be used.",
			},
			"resource_group": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Scope Resource Group",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"environment": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("AzureCloud"),
				Description: "Environment (Azure Cloud type)",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
				Validators: []validator.String{
					stringvalidator.OneOf("AzureCloud", "AzureChinaCloud", "AzureUSGovernment", "AzureGermanCloud", "AzureStack"),
				},
			},
			"service_endpoint_authentication_scheme": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("ServicePrincipal"),
				Description: "The AzureRM Service Endpoint Authentication Scheme: `WorkloadIdentityFederation`, `ManagedServiceIdentity`, `ServicePrincipal` or `PublishProfile`.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
				Validators: []validator.String{
					stringvalidator.OneOf("WorkloadIdentityFederation", "ManagedServiceIdentity", "ServicePrincipal", "PublishProfile"),
				},
			},
			"server_url": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "A URL to the server for AzureStack environments.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
					endpointUseStateForUnknown{},
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^https?://`),
						"must be a valid URL beginning with http:// or https://",
					),
				},
			},
			"workload_identity_federation_issuer": rschema.StringAttribute{
				Computed:    true,
				Description: "The issuer of the workload identity federation service principal.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"workload_identity_federation_subject": rschema.StringAttribute{
				Computed:    true,
				Description: "The subject of the workload identity federation service principal.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"azurerm_ml_workspace_name": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure Machine Learning workspace name; scopes the service endpoint to that workspace. Requires `azurerm_ml_workspace_location`, `azurerm_subscription_id` and `resource_group`.",
			},
			"azurerm_ml_workspace_location": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "The Azure Machine Learning workspace location. Requires `azurerm_ml_workspace_name`.",
			},
			"publish_profile": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The publish profile document (XML), used and required when `service_endpoint_authentication_scheme` is `PublishProfile`. The service never returns it.",
			},
			"role": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The RBAC role assigned to the service principal that Azure DevOps creates automatically (a service principal or workload identity federation endpoint without a `credentials` block).",
			},
			"access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The on-behalf-of access token used to create the service principal automatically, or to fetch the publish profile. The service never returns it.",
			},
			"access_token_fetching_method": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How the access token is fetched. Sent together with `access_token`.",
			},
			"obo_authorization": rschema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Marks the connection as created on behalf of the signed-in user (`data.oboAuthorization`).",
			},
			"app_object_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal's associated application.",
			},
			"spn_object_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal.",
			},
			"az_spn_role_assignment_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The service principal role assignment ID.",
			},
			"az_spn_role_permissions": rschema.StringAttribute{
				Computed:    true,
				Description: "The permissions of the service principal role assignment.",
			},
			"resource_id": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The Azure resource identifier of the scope. Required when `service_endpoint_authentication_scheme` is `PublishProfile` (the resource the publish profile belongs to); otherwise set by the service.",
			},
			"identity_type": rschema.StringAttribute{
				Computed:    true,
				Description: "The identity type the service reports for the connection, for example `AppRegistrationManual`.",
			},
			"scope_level": rschema.StringAttribute{
				Computed:    true,
				Description: "The scope level the service reports for the connection: `Subscription`, `ManagementGroup` or `AzureMLWorkspace`.",
			},
			"creation_mode": rschema.StringAttribute{
				Computed:    true,
				Description: "How the connection was created: `Manual` (with `credentials`) or `Automatic`.",
			},
			"is_draft": rschema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service reports the connection as a draft.",
			},
			"revert_scheme_deadline": rschema.StringAttribute{
				Computed:    true,
				Description: "The ISO 8601 time until which the connection can be converted back to its original authentication scheme, when the service sets one.",
			},
			"workload_identity_federation_issuer_type": rschema.StringAttribute{
				Computed:    true,
				Description: "The type of the workload identity federation issuer.",
			},
			"service_principal_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The service principal ID.",
				// No UseStateForUnknown here — ModifyPlan sets this from credentials
				// or state as appropriate, ensuring idempotency on re-plan and correct
				// value propagation on update.
			},
		},
		Blocks: map[string]rschema.Block{
			"credentials": rschema.ListNestedBlock{
				Description: "Service principal credentials.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"serviceprincipalid": rschema.StringAttribute{
							Required:    true,
							Description: "The service principal id which should be used.",
							Validators: []validator.String{
								stringvalidator.LengthAtLeast(1),
							},
						},
						"serviceprincipalkey": rschema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     stringdefault.StaticString(""),
							Description: "The service principal key.",
						},
						"serviceprincipalcertificate": rschema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     stringdefault.StaticString(""),
							Description: "The service principal certificate.",
						},
					},
				},
			},
			"features": rschema.ListNestedBlock{
				Description: "Feature flags.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"validate": rschema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether or not to validate connection with Azure after create or update operations.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"service_endpoint_id": dschema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The service endpoint ID.",
			},
			"service_endpoint_name": dschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The service endpoint name.",
			},
			"description": dschema.StringAttribute{
				Computed:    true,
				Description: "The service endpoint description.",
			},
			"azurerm_spn_tenantid": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal tenant id.",
			},
			"azurerm_subscription_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure subscription Id.",
			},
			"azurerm_subscription_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure subscription name.",
			},
			"azurerm_management_group_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure managementGroup Id.",
			},
			"azurerm_management_group_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure managementGroup name.",
			},
			"resource_group": dschema.StringAttribute{
				Computed:    true,
				Description: "Scope Resource Group.",
			},
			"environment": dschema.StringAttribute{
				Computed:    true,
				Description: "Environment (Azure Cloud type).",
			},
			"service_endpoint_authentication_scheme": dschema.StringAttribute{
				Computed:    true,
				Description: "The AzureRM Service Endpoint Authentication Scheme.",
			},
			"server_url": dschema.StringAttribute{
				Computed:    true,
				Description: "A URL to the server (for AzureStack environments).",
			},
			"service_principal_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal ID.",
			},
			"workload_identity_federation_issuer": dschema.StringAttribute{
				Computed:    true,
				Description: "The issuer of the workload identity federation service principal.",
			},
			"workload_identity_federation_subject": dschema.StringAttribute{
				Computed:    true,
				Description: "The subject of the workload identity federation service principal.",
			},
		},
		ValidateConfig: serviceEndpointAzureRMValidateConfig,
		ModifyPlan:     serviceEndpointAzureRMModifyPlan,
		ImportValues: map[string]attr.Value{
			"azurerm_subscription_id":       types.StringValue(""),
			"azurerm_subscription_name":     types.StringValue(""),
			"azurerm_management_group_id":   types.StringValue(""),
			"azurerm_management_group_name": types.StringValue(""),
			"azurerm_ml_workspace_name":     types.StringValue(""),
			"azurerm_ml_workspace_location": types.StringValue(""),
			"resource_group":                types.StringValue(""),
		},
		Expand: func(ctx context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			model, diags := modelOf[serviceEndpointAzureRMModel](ctx, serviceEndpointAzureRMSpec().resourceAttrTypes(), plan)
			if diags.HasError() {
				return endpointWire{}, diags
			}
			ep, err := (&azureRMKind{}).expandToServiceEndpoint(&model)
			if err != nil {
				return endpointWire{}, expandError(err)
			}
			return wireOfEndpoint(ep), diags
		},
		WriteState: func(ctx context.Context, plan, _ endpointValues, written *serviceendpoint.ServiceEndpoint, _ endpointWire) (endpointValues, error) {
			attrTypes := serviceEndpointAzureRMSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointAzureRMModel](ctx, attrTypes, plan)
			if diags.HasError() {
				return plan, fmt.Errorf("%s", diags.Errors()[0].Detail())
			}
			if err := (&azureRMKind{}).flattenFromServiceEndpoint(ctx, written, &model); err != nil {
				return plan, err
			}
			values, diags := valuesOf(ctx, attrTypes, model)
			if diags.HasError() {
				return plan, fmt.Errorf("%s", diags.Errors()[0].Detail())
			}
			return values, nil
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureRMSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointAzureRMModel](ctx, attrTypes, state)
			if diags.HasError() {
				return state, diags
			}
			if err := (&azureRMKind{}).flattenFromServiceEndpoint(ctx, ep, &model); err != nil {
				diags.AddError("Error reading service endpoint response", err.Error())
				return state, diags
			}
			recoverManualCredentials(&model)
			values, d := valuesOf(ctx, attrTypes, model)
			diags.Append(d...)
			return values, diags
		},
		// State is saved before the connection is validated: a failed validation leaves the
		// endpoint in state, tainted, so the next apply replaces it and destroy removes it.
		AfterWrite: func(ctx context.Context, c *client.AggregatedClient, _ idOp, state endpointValues, sent, _ *serviceendpoint.ServiceEndpoint) diag.Diagnostics {
			var diags diag.Diagnostics
			model, d := modelOf[serviceEndpointAzureRMModel](ctx, serviceEndpointAzureRMSpec().resourceAttrTypes(), state)
			diags.Append(d...)
			if diags.HasError() {
				return diags
			}
			(&azureRMKind{client: c}).validateConnectionIfRequested(ctx, &model, sent, &diags)
			return diags
		},
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureRMSpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointAzureRMDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			config.ServiceEndpointID = types.StringValue(ep.Id.String())
			if ep.Name != nil {
				config.ServiceEndpointName = types.StringValue(*ep.Name)
			}

			if ep.Description != nil {
				config.Description = types.StringValue(*ep.Description)
			} else {
				config.Description = types.StringValue("")
			}

			if ep.Authorization != nil && ep.Authorization.Scheme != nil {
				config.ServiceEndpointAuthenticationScheme = types.StringValue(*ep.Authorization.Scheme)
			}

			if ep.Authorization != nil && ep.Authorization.Parameters != nil {
				params := *ep.Authorization.Parameters
				if v, ok := params["tenantid"]; ok {
					config.AzureRMSpnTenantID = types.StringValue(v)
				}
				if v, ok := params["serviceprincipalid"]; ok {
					config.ServicePrincipalID = types.StringValue(v)
				}
				if v, ok := params["workloadIdentityFederationIssuer"]; ok {
					config.WorkloadIdentityFederationIssuer = types.StringValue(v)
				}
				if v, ok := params["workloadIdentityFederationSubject"]; ok {
					config.WorkloadIdentityFederationSubject = types.StringValue(v)
				}
				if scopeVal, ok := params["scope"]; ok {
					parts := strings.Split(scopeVal, "/")
					if len(parts) == 5 {
						config.ResourceGroup = types.StringValue(parts[4])
					}
				}
			}

			if ep.Data != nil {
				data := *ep.Data
				if v, ok := data["environment"]; ok {
					config.Environment = types.StringValue(v)
				}
				if v, ok := data["subscriptionId"]; ok {
					config.AzureRMSubscriptionID = types.StringValue(v)
				}
				if v, ok := data["subscriptionName"]; ok {
					config.AzureRMSubscriptionName = types.StringValue(v)
				}
				if v, ok := data["managementGroupId"]; ok {
					config.AzureRMManagementGroupID = types.StringValue(v)
				}
				if v, ok := data["managementGroupName"]; ok {
					config.AzureRMManagementGroupName = types.StringValue(v)
				}
			}

			if ep.Url != nil {
				config.ServerURL = types.StringValue(*ep.Url)
			}
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

// serviceEndpointAzureRMCredentialsModel maps the credentials block.
type serviceEndpointAzureRMCredentialsModel struct {
	ServicePrincipalID          types.String `tfsdk:"serviceprincipalid"`
	ServicePrincipalKey         types.String `tfsdk:"serviceprincipalkey"`
	ServicePrincipalCertificate types.String `tfsdk:"serviceprincipalcertificate"`
}

// serviceEndpointAzureRMFeaturesModel maps the features block.
type serviceEndpointAzureRMFeaturesModel struct {
	Validate types.Bool `tfsdk:"validate"`
}

// serviceEndpointAzureRMModel is the resource state model.
type serviceEndpointAzureRMModel struct {
	ID                                   types.String                             `tfsdk:"id"`
	ProjectID                            types.String                             `tfsdk:"project_id"`
	ServiceEndpointName                  types.String                             `tfsdk:"service_endpoint_name"`
	Description                          types.String                             `tfsdk:"description"`
	Authorization                        types.Map                                `tfsdk:"authorization"`
	AzureRMSpnTenantID                   types.String                             `tfsdk:"azurerm_spn_tenantid"`
	AzureRMSubscriptionID                types.String                             `tfsdk:"azurerm_subscription_id"`
	AzureRMSubscriptionName              types.String                             `tfsdk:"azurerm_subscription_name"`
	AzureRMManagementGroupID             types.String                             `tfsdk:"azurerm_management_group_id"`
	AzureRMManagementGroupName           types.String                             `tfsdk:"azurerm_management_group_name"`
	ResourceGroup                        types.String                             `tfsdk:"resource_group"`
	Environment                          types.String                             `tfsdk:"environment"`
	ServiceEndpointAuthenticationScheme  types.String                             `tfsdk:"service_endpoint_authentication_scheme"`
	ServerURL                            types.String                             `tfsdk:"server_url"`
	WorkloadIdentityFederationIssuer     types.String                             `tfsdk:"workload_identity_federation_issuer"`
	WorkloadIdentityFederationSubject    types.String                             `tfsdk:"workload_identity_federation_subject"`
	ServicePrincipalID                   types.String                             `tfsdk:"service_principal_id"`
	AzureRMMLWorkspaceName               types.String                             `tfsdk:"azurerm_ml_workspace_name"`
	AzureRMMLWorkspaceLocation           types.String                             `tfsdk:"azurerm_ml_workspace_location"`
	PublishProfile                       types.String                             `tfsdk:"publish_profile"`
	Role                                 types.String                             `tfsdk:"role"`
	AccessToken                          types.String                             `tfsdk:"access_token"`
	AccessTokenFetchingMethod            types.String                             `tfsdk:"access_token_fetching_method"`
	OBOAuthorization                     types.Bool                               `tfsdk:"obo_authorization"`
	AppObjectID                          types.String                             `tfsdk:"app_object_id"`
	SpnObjectID                          types.String                             `tfsdk:"spn_object_id"`
	AzSpnRoleAssignmentID                types.String                             `tfsdk:"az_spn_role_assignment_id"`
	AzSpnRolePermissions                 types.String                             `tfsdk:"az_spn_role_permissions"`
	ResourceID                           types.String                             `tfsdk:"resource_id"`
	IdentityType                         types.String                             `tfsdk:"identity_type"`
	ScopeLevel                           types.String                             `tfsdk:"scope_level"`
	CreationMode                         types.String                             `tfsdk:"creation_mode"`
	IsDraft                              types.Bool                               `tfsdk:"is_draft"`
	RevertSchemeDeadline                 types.String                             `tfsdk:"revert_scheme_deadline"`
	WorkloadIdentityFederationIssuerType types.String                             `tfsdk:"workload_identity_federation_issuer_type"`
	Credentials                          []serviceEndpointAzureRMCredentialsModel `tfsdk:"credentials"`
	Features                             []serviceEndpointAzureRMFeaturesModel    `tfsdk:"features"`
}

// serviceEndpointAzureRMModifyPlan propagates service_principal_id from credentials[0].serviceprincipalid
// when credentials are present, so the plan always carries the correct known value.
//
// Without this, UseStateForUnknown would freeze the old SPN-ID in the plan during
// Update, causing a "provider produced inconsistent result" panic when the API
// returns the newly configured SPN-ID. With this modifier:
//   - Create: credentials.serviceprincipalid is known → plan matches API response.
//   - Update (changed creds): new ID is known → plan matches new API response.
//   - Idempotency re-plan: ID unchanged → plan matches state → no diff.
//   - No credentials (Automatic/MSI/WIF): fall back to prior state value if known.
func serviceEndpointAzureRMModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Only act on create/update (plan is non-null).
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan serviceEndpointAzureRMModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(plan.Credentials) > 0 {
		spID := plan.Credentials[0].ServicePrincipalID
		if !spID.IsNull() && !spID.IsUnknown() {
			// Credentials are explicitly configured — the API will store exactly this ID.
			plan.ServicePrincipalID = spID
			resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
			return
		}
	}

	// No credentials block (Automatic/MSI/WIF) or SPN-ID is unknown.
	// Fall back to prior state value when known, to avoid spurious diffs.
	if !req.State.Raw.IsNull() {
		var state serviceEndpointAzureRMModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !state.ServicePrincipalID.IsNull() && !state.ServicePrincipalID.IsUnknown() {
			plan.ServicePrincipalID = state.ServicePrincipalID
			resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		}
	}
}

// azureRMKind carries the parts of the Azure RM mapping that need the client (the connection test).
type azureRMKind struct {
	client *client.AggregatedClient
}

// serviceEndpointAzureRMDataModel is the data source state model.
type serviceEndpointAzureRMDataModel struct {
	ProjectID                           types.String `tfsdk:"project_id"`
	ServiceEndpointID                   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName                 types.String `tfsdk:"service_endpoint_name"`
	Description                         types.String `tfsdk:"description"`
	AzureRMSpnTenantID                  types.String `tfsdk:"azurerm_spn_tenantid"`
	AzureRMSubscriptionID               types.String `tfsdk:"azurerm_subscription_id"`
	AzureRMSubscriptionName             types.String `tfsdk:"azurerm_subscription_name"`
	AzureRMManagementGroupID            types.String `tfsdk:"azurerm_management_group_id"`
	AzureRMManagementGroupName          types.String `tfsdk:"azurerm_management_group_name"`
	ResourceGroup                       types.String `tfsdk:"resource_group"`
	Environment                         types.String `tfsdk:"environment"`
	ServiceEndpointAuthenticationScheme types.String `tfsdk:"service_endpoint_authentication_scheme"`
	ServerURL                           types.String `tfsdk:"server_url"`
	ServicePrincipalID                  types.String `tfsdk:"service_principal_id"`
	WorkloadIdentityFederationIssuer    types.String `tfsdk:"workload_identity_federation_issuer"`
	WorkloadIdentityFederationSubject   types.String `tfsdk:"workload_identity_federation_subject"`
}
