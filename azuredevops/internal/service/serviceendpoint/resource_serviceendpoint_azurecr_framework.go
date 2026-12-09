package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// NewServiceEndpointAzureCRResource returns the betterado_serviceendpoint_azurecr resource.
func NewServiceEndpointAzureCRResource() resource.Resource {
	return newEndpointResource(serviceEndpointAzureCRSpec())
}

// NewServiceEndpointAzureCRDataSource returns the betterado_serviceendpoint_azurecr data source.
func NewServiceEndpointAzureCRDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAzureCRSpec())
}

func serviceEndpointAzureCRSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "azurecr",
		EndpointType:    azureCRServiceEndpointType,
		Description:     "Manages an Azure Container Registry Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Azure Container Registry service endpoint.",
		Style: endpointStyle{
			Subject:              "AzureCR service endpoint",
			ParseProject:         projectForEveryOp(parseProjectAsAttributeError),
			ParseID:              sameForEveryOp(parseWithError("Invalid service endpoint ID in state")),
			NoIDDetail:           "The service returned no endpoint.",
			UpdateNoResultDetail: "The service returned no endpoint.",
			DataNoValidators:     true, DataFillsEverything: true, DataNoAuthorization: true,
		},
		Attributes: map[string]rschema.Attribute{
			"azurecr_spn_tenantid": rschema.StringAttribute{
				Required:    true,
				Description: "The service principal tenant id which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"azurecr_subscription_id": rschema.StringAttribute{
				Required:    true,
				Description: "The Azure subscription Id which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"azurecr_subscription_name": rschema.StringAttribute{
				Required:    true,
				Description: "The Azure subscription name which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"azurecr_name": rschema.StringAttribute{
				Required:    true,
				Description: "The AzureContainerRegistry registry which should be used.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"resource_group": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "Scope Resource Group. When empty, the scope of the connection is the registry under the subscription, without a resource group segment.",
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"service_endpoint_authentication_scheme": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(string(ServicePrincipal)),
				Description: "The AzureCR Service Endpoint Authentication Scheme: 'WorkloadIdentityFederation', 'ManagedServiceIdentity' or 'ServicePrincipal'.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(ServicePrincipal),
						string(WorkloadIdentityFederation),
						string(ManagedServiceIdentity),
					),
				},
				PlanModifiers: []planmodifier.String{
					endpointRequiresReplace{},
				},
			},
			"role": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The RBAC role assigned to the service principal that Azure DevOps creates automatically (a `ServicePrincipal` or `WorkloadIdentityFederation` connection without a `credentials` block). Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
					endpointRequiresReplace{},
				},
			},
			"access_token": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The on-behalf-of access token used to create the service principal automatically. The service never returns it.",
			},
			"access_token_fetching_method": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How the access token is fetched. Sent together with `access_token`.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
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
				Description: "The subject of the workload identity federation service principal. It names the service connection, so renaming the connection changes it.",
				// No UseStateForUnknown: ModifyPlan keeps the prior value unless the connection is renamed.
			},
			"workload_identity_federation_issuer_type": rschema.StringAttribute{
				Computed:    true,
				Description: "The type of the workload identity federation issuer.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"app_object_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal's associated application.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"spn_object_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"az_spn_role_assignment_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The service principal role assignment ID.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"az_spn_role_permissions": rschema.StringAttribute{
				Computed:    true,
				Description: "The service principal role permissions.",
				PlanModifiers: []planmodifier.String{
					endpointUseStateForUnknown{},
				},
			},
			"service_principal_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The service principal id.",
				// No UseStateForUnknown here: ModifyPlan sets it from credentials or
				// from the prior state, so an update of credentials plans the new value.
			},
			"registry_id": rschema.StringAttribute{
				Computed:    true,
				Description: "The ARM resource ID of the container registry the connection points at (`data.registryId`).",
			},
			"login_server": rschema.StringAttribute{
				Computed:    true,
				Description: "The login server of the container registry (`<azurecr_name>.azurecr.io`).",
			},
			"creation_mode": rschema.StringAttribute{
				Computed:    true,
				Description: "How the connection was created: `Manual` (with `credentials`) or `Automatic`.",
			},
		},
		Blocks: map[string]rschema.Block{
			"credentials": rschema.ListNestedBlock{
				Description: "Service principal credentials for a manually created `ServicePrincipal` or `WorkloadIdentityFederation` connection. Omit the block to let Azure DevOps create the service principal automatically.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				PlanModifiers: []planmodifier.List{
					seAzureCRCredentialsReplace(),
				},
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
							Description: "The service principal key. The service never returns it.",
						},
						"serviceprincipalcertificate": rschema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     stringdefault.StaticString(""),
							Description: "The service principal certificate. The service never returns it.",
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
			"workload_identity_federation_issuer": dschema.StringAttribute{
				Computed:    true,
				Description: "The issuer of the workload identity federation service principal.",
			},
			"workload_identity_federation_subject": dschema.StringAttribute{
				Computed:    true,
				Description: "The subject of the workload identity federation service principal.",
			},
			"azurecr_spn_tenantid": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal tenant id.",
			},
			"azurecr_subscription_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure subscription Id.",
			},
			"azurecr_subscription_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The Azure subscription name.",
			},
			"resource_group": dschema.StringAttribute{
				Computed:    true,
				Description: "Scope Resource Group.",
			},
			"azurecr_name": dschema.StringAttribute{
				Computed:    true,
				Description: "The AzureContainerRegistry name.",
			},
			"app_object_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal's application.",
			},
			"spn_object_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal.",
			},
			"az_spn_role_assignment_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal role assignment ID.",
			},
			"az_spn_role_permissions": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal role permissions.",
			},
			"service_principal_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The service principal ID.",
			},
			"service_endpoint_authentication_scheme": dschema.StringAttribute{
				Computed:    true,
				Description: "The authentication scheme.",
			},
		},
		ValidateConfig: serviceEndpointAzureCRValidateConfig,
		ModifyPlan:     serviceEndpointAzureCRModifyPlan,
		// A connection whose credentials the service could not validate is flagged failed and left out
		// of a lookup by name unless asked for: it is still the connection the configuration names.
		DataIncludeFailed: true,
		ExpandWithPrior: func(ctx context.Context, plan, prior endpointValues) (endpointWire, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureCRSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointAzureCRModel](ctx, attrTypes, plan)
			if diags.HasError() {
				return endpointWire{}, diags
			}
			projectID, err := uuid.Parse(model.ProjectID.ValueString())
			if err != nil {
				diags.AddAttributeError(path.Root("project_id"), "Invalid project ID", err.Error())
				return endpointWire{}, diags
			}
			if prior != nil {
				priorModel, d := modelOf[serviceEndpointAzureCRModel](ctx, attrTypes, prior)
				diags.Append(d...)
				if diags.HasError() {
					return endpointWire{}, diags
				}
				// Carry forward computed fields from state during update.
				serviceEndpointAzureCRCarryForward(&model, priorModel)
			}
			ep, d := seAzureCRBuildEndpoint(ctx, &model, &projectID, model.ServiceEndpointName.ValueString(), model.Description.ValueString(), prior != nil)
			diags.Append(d...)
			if diags.HasError() {
				return endpointWire{}, diags
			}
			return wireOfEndpoint(ep), diags
		},
		WriteStateDiags: func(ctx context.Context, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, _ endpointWire) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureCRSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointAzureCRModel](ctx, attrTypes, plan)
			if diags.HasError() {
				return plan, diags
			}
			if prior != nil {
				priorModel, d := modelOf[serviceEndpointAzureCRModel](ctx, attrTypes, prior)
				diags.Append(d...)
				if diags.HasError() {
					return plan, diags
				}
				serviceEndpointAzureCRCarryForward(&model, priorModel)
			}
			diags.Append(seAzureCRFlattenResponse(ctx, written, &model)...)
			if diags.HasError() {
				return plan, diags
			}
			values, d := valuesOf(ctx, attrTypes, model)
			diags.Append(d...)
			return values, diags
		},
		Refresh: func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureCRSpec().resourceAttrTypes()
			model, diags := modelOf[serviceEndpointAzureCRModel](ctx, attrTypes, state)
			if diags.HasError() {
				return state, diags
			}
			diags.Append(seAzureCRFlattenResponse(ctx, ep, &model)...)
			if diags.HasError() {
				return state, diags
			}
			values, d := valuesOf(ctx, attrTypes, model)
			diags.Append(d...)
			return values, diags
		},
		DataFill: func(ctx context.Context, base endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			attrTypes := serviceEndpointAzureCRSpec().dataAttrTypes()
			config, diags := modelOf[serviceEndpointAzureCRDataModel](ctx, attrTypes, base)
			if diags.HasError() {
				return base, diags
			}
			config.ServiceEndpointID = types.StringValue(ep.Id.String())
			if ep.Name != nil {
				config.ServiceEndpointName = types.StringValue(*ep.Name)
			}

			if ep.Description != nil {
				config.Description = types.StringValue(*ep.Description)
			}

			if ep.Authorization != nil && ep.Authorization.Scheme != nil {
				config.ServiceEndpointAuthenticationScheme = types.StringValue(*ep.Authorization.Scheme)
			}

			if ep.Authorization != nil && ep.Authorization.Parameters != nil {
				params := *ep.Authorization.Parameters
				if v, ok := seAzureCRLookup(params, "tenantId"); ok {
					config.AzureCRSpnTenantID = types.StringValue(v)
				}
				if v, ok := seAzureCRLookup(params, "serviceprincipalid"); ok {
					config.ServicePrincipalID = types.StringValue(v)
				}
				if v, ok := seAzureCRLookup(params, "workloadIdentityFederationIssuer"); ok {
					config.WorkloadIdentityFederationIssuer = types.StringValue(v)
				}
				if v, ok := seAzureCRLookup(params, "workloadIdentityFederationSubject"); ok {
					config.WorkloadIdentityFederationSubject = types.StringValue(v)
				}
				if scopeVal, ok := seAzureCRLookup(params, "scope"); ok {
					resourceGroup, registryName := seAzureCRParseScope(scopeVal)
					config.ResourceGroup = types.StringValue(resourceGroup)
					if registryName != "" {
						config.AzureCRName = types.StringValue(registryName)
					}
				}
			}

			if ep.Data != nil {
				data := *ep.Data
				if v, ok := data["subscriptionId"]; ok {
					config.AzureCRSubscriptionID = types.StringValue(v)
				}
				if v, ok := data["subscriptionName"]; ok {
					config.AzureCRSubscriptionName = types.StringValue(v)
				}
				if v, ok := data["appObjectId"]; ok {
					config.AppObjectID = types.StringValue(v)
				}
				if v, ok := data["spnObjectId"]; ok {
					config.SpnObjectID = types.StringValue(v)
				}
				if v, ok := data["azureSpnPermissions"]; ok {
					config.AzSpnRolePermissions = types.StringValue(v)
				}
				if v, ok := data["azureSpnRoleAssignmentId"]; ok {
					config.AzSpnRoleAssignmentID = types.StringValue(v)
				}
			}
			values, d := valuesOf(ctx, attrTypes, config)
			diags.Append(d...)
			return values, diags
		},
	}
}

// serviceEndpointAzureCRCredentialsModel maps the credentials block.
type serviceEndpointAzureCRCredentialsModel struct {
	ServicePrincipalID          types.String `tfsdk:"serviceprincipalid"`
	ServicePrincipalKey         types.String `tfsdk:"serviceprincipalkey"`
	ServicePrincipalCertificate types.String `tfsdk:"serviceprincipalcertificate"`
}

type serviceEndpointAzureCRModel struct {
	ID                                   types.String                             `tfsdk:"id"`
	ProjectID                            types.String                             `tfsdk:"project_id"`
	ServiceEndpointName                  types.String                             `tfsdk:"service_endpoint_name"`
	Description                          types.String                             `tfsdk:"description"`
	AzureCRSpnTenantID                   types.String                             `tfsdk:"azurecr_spn_tenantid"`
	AzureCRSubscriptionID                types.String                             `tfsdk:"azurecr_subscription_id"`
	AzureCRSubscriptionName              types.String                             `tfsdk:"azurecr_subscription_name"`
	AzureCRName                          types.String                             `tfsdk:"azurecr_name"`
	ResourceGroup                        types.String                             `tfsdk:"resource_group"`
	ServiceEndpointAuthenticationScheme  types.String                             `tfsdk:"service_endpoint_authentication_scheme"`
	Role                                 types.String                             `tfsdk:"role"`
	AccessToken                          types.String                             `tfsdk:"access_token"`
	AccessTokenFetchingMethod            types.String                             `tfsdk:"access_token_fetching_method"`
	WorkloadIdentityFederationIssuer     types.String                             `tfsdk:"workload_identity_federation_issuer"`
	WorkloadIdentityFederationSubject    types.String                             `tfsdk:"workload_identity_federation_subject"`
	WorkloadIdentityFederationIssuerType types.String                             `tfsdk:"workload_identity_federation_issuer_type"`
	AppObjectID                          types.String                             `tfsdk:"app_object_id"`
	SpnObjectID                          types.String                             `tfsdk:"spn_object_id"`
	AzSpnRoleAssignmentID                types.String                             `tfsdk:"az_spn_role_assignment_id"`
	AzSpnRolePermissions                 types.String                             `tfsdk:"az_spn_role_permissions"`
	ServicePrincipalID                   types.String                             `tfsdk:"service_principal_id"`
	RegistryID                           types.String                             `tfsdk:"registry_id"`
	LoginServer                          types.String                             `tfsdk:"login_server"`
	CreationMode                         types.String                             `tfsdk:"creation_mode"`
	Authorization                        types.Map                                `tfsdk:"authorization"`
	Credentials                          []serviceEndpointAzureCRCredentialsModel `tfsdk:"credentials"`
}

// seAzureCRCredentialsReplaceModifier replaces the connection when a credentials
// block it already has changes or goes away: the service rejects an update of
// the authorization data of an Azure Container Registry connection. A block
// added to a connection that has none (after an import) is applied in place.
type seAzureCRCredentialsReplaceModifier struct{}

func (m seAzureCRCredentialsReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when the credentials change"
}

func (m seAzureCRCredentialsReplaceModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m seAzureCRCredentialsReplaceModifier) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || len(req.StateValue.Elements()) == 0 {
		return
	}
	if req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

func seAzureCRCredentialsReplace() planmodifier.List { return seAzureCRCredentialsReplaceModifier{} }

// ModifyPlan resolves computed-only fields to known values when the plan would
// otherwise show them as unknown (causing non-empty re-plans): the service
// principal id follows the credentials block when there is one, every other
// computed value keeps the prior state.
func serviceEndpointAzureCRModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan serviceEndpointAzureCRModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if len(plan.Credentials) > 0 {
		if id := plan.Credentials[0].ServicePrincipalID; !id.IsNull() && !id.IsUnknown() {
			// The service stores exactly the configured principal id.
			plan.ServicePrincipalID = id
		}
	}

	if !req.State.Raw.IsNull() {
		var state serviceEndpointAzureCRModel
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
		// Preserve computed fields from prior state when plan shows unknown.
		if plan.ServicePrincipalID.IsUnknown() && !state.ServicePrincipalID.IsNull() {
			plan.ServicePrincipalID = state.ServicePrincipalID
		}
		if plan.WorkloadIdentityFederationIssuer.IsUnknown() && !state.WorkloadIdentityFederationIssuer.IsNull() {
			plan.WorkloadIdentityFederationIssuer = state.WorkloadIdentityFederationIssuer
		}
		// The subject is built from the name of the connection: a rename changes it.
		if plan.WorkloadIdentityFederationSubject.IsUnknown() && !state.WorkloadIdentityFederationSubject.IsNull() &&
			plan.ServiceEndpointName.Equal(state.ServiceEndpointName) {
			plan.WorkloadIdentityFederationSubject = state.WorkloadIdentityFederationSubject
		}
		if plan.AppObjectID.IsUnknown() && !state.AppObjectID.IsNull() {
			plan.AppObjectID = state.AppObjectID
		}
		if plan.SpnObjectID.IsUnknown() && !state.SpnObjectID.IsNull() {
			plan.SpnObjectID = state.SpnObjectID
		}
		if plan.AzSpnRoleAssignmentID.IsUnknown() && !state.AzSpnRoleAssignmentID.IsNull() {
			plan.AzSpnRoleAssignmentID = state.AzSpnRoleAssignmentID
		}
		if plan.AzSpnRolePermissions.IsUnknown() && !state.AzSpnRolePermissions.IsNull() {
			plan.AzSpnRolePermissions = state.AzSpnRolePermissions
		}
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// serviceEndpointAzureCRCarryForward keeps the computed values an update does not set from the prior state.
func serviceEndpointAzureCRCarryForward(plan *serviceEndpointAzureCRModel, prior serviceEndpointAzureCRModel) {
	if plan.ServicePrincipalID.IsUnknown() || plan.ServicePrincipalID.IsNull() {
		plan.ServicePrincipalID = prior.ServicePrincipalID
	}
	if plan.AppObjectID.IsUnknown() || plan.AppObjectID.IsNull() {
		plan.AppObjectID = prior.AppObjectID
	}
	if plan.SpnObjectID.IsUnknown() || plan.SpnObjectID.IsNull() {
		plan.SpnObjectID = prior.SpnObjectID
	}
	if plan.AzSpnRoleAssignmentID.IsUnknown() || plan.AzSpnRoleAssignmentID.IsNull() {
		plan.AzSpnRoleAssignmentID = prior.AzSpnRoleAssignmentID
	}
	if plan.AzSpnRolePermissions.IsUnknown() || plan.AzSpnRolePermissions.IsNull() {
		plan.AzSpnRolePermissions = prior.AzSpnRolePermissions
	}
}

// serviceEndpointAzureCRDataModel is the data source state model.
type serviceEndpointAzureCRDataModel struct {
	ProjectID                           types.String `tfsdk:"project_id"`
	ServiceEndpointID                   types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointName                 types.String `tfsdk:"service_endpoint_name"`
	AzureCRSpnTenantID                  types.String `tfsdk:"azurecr_spn_tenantid"`
	AzureCRSubscriptionID               types.String `tfsdk:"azurecr_subscription_id"`
	AzureCRSubscriptionName             types.String `tfsdk:"azurecr_subscription_name"`
	ResourceGroup                       types.String `tfsdk:"resource_group"`
	AzureCRName                         types.String `tfsdk:"azurecr_name"`
	AppObjectID                         types.String `tfsdk:"app_object_id"`
	SpnObjectID                         types.String `tfsdk:"spn_object_id"`
	AzSpnRoleAssignmentID               types.String `tfsdk:"az_spn_role_assignment_id"`
	AzSpnRolePermissions                types.String `tfsdk:"az_spn_role_permissions"`
	ServicePrincipalID                  types.String `tfsdk:"service_principal_id"`
	ServiceEndpointAuthenticationScheme types.String `tfsdk:"service_endpoint_authentication_scheme"`
	Description                         types.String `tfsdk:"description"`
	WorkloadIdentityFederationIssuer    types.String `tfsdk:"workload_identity_federation_issuer"`
	WorkloadIdentityFederationSubject   types.String `tfsdk:"workload_identity_federation_subject"`
}
