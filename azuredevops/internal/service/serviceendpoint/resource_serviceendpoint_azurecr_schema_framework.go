package serviceendpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *ServiceEndpointAzureCRResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure Container Registry Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureCRDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"azurecr_spn_tenantid": schema.StringAttribute{
				Required:    true,
				Description: "The service principal tenant id which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"azurecr_subscription_id": schema.StringAttribute{
				Required:    true,
				Description: "The Azure subscription Id which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"azurecr_subscription_name": schema.StringAttribute{
				Required:    true,
				Description: "The Azure subscription name which should be used. Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"azurecr_name": schema.StringAttribute{
				Required:    true,
				Description: "The AzureContainerRegistry registry which should be used.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"resource_group": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureCRDefaultString(""),
				Description: "Scope Resource Group. When empty, the scope of the connection is the registry under the subscription, without a resource group segment.",
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"service_endpoint_authentication_scheme": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seAzureCRDefaultString(string(ServicePrincipal)),
				Description: "The AzureCR Service Endpoint Authentication Scheme: 'WorkloadIdentityFederation', 'ManagedServiceIdentity' or 'ServicePrincipal'.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(ServicePrincipal),
						string(WorkloadIdentityFederation),
						string(ManagedServiceIdentity),
					),
				},
				PlanModifiers: []planmodifier.String{
					seAzureCRRequiresReplace(),
				},
			},
			"role": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The RBAC role assigned to the service principal that Azure DevOps creates automatically (a `ServicePrincipal` or `WorkloadIdentityFederation` connection without a `credentials` block). Changing it replaces the connection: the service does not update it.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
					seAzureCRRequiresReplace(),
				},
			},
			"access_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The on-behalf-of access token used to create the service principal automatically. The service never returns it.",
			},
			"access_token_fetching_method": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "How the access token is fetched. Sent together with `access_token`.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"workload_identity_federation_issuer": schema.StringAttribute{
				Computed:    true,
				Description: "The issuer of the workload identity federation service principal.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"workload_identity_federation_subject": schema.StringAttribute{
				Computed:    true,
				Description: "The subject of the workload identity federation service principal. It names the service connection, so renaming the connection changes it.",
				// No UseStateForUnknown: ModifyPlan keeps the prior value unless the connection is renamed.
			},
			"workload_identity_federation_issuer_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the workload identity federation issuer.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"app_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal's associated application.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"spn_object_id": schema.StringAttribute{
				Computed:    true,
				Description: "The object ID of the service principal.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"az_spn_role_assignment_id": schema.StringAttribute{
				Computed:    true,
				Description: "The service principal role assignment ID.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"az_spn_role_permissions": schema.StringAttribute{
				Computed:    true,
				Description: "The service principal role permissions.",
				PlanModifiers: []planmodifier.String{
					seAzureCRUseStateForUnknown(),
				},
			},
			"service_principal_id": schema.StringAttribute{
				Computed:    true,
				Description: "The service principal id.",
				// No UseStateForUnknown here: ModifyPlan sets it from credentials or
				// from the prior state, so an update of credentials plans the new value.
			},
			"registry_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ARM resource ID of the container registry the connection points at (`data.registryId`).",
			},
			"login_server": schema.StringAttribute{
				Computed:    true,
				Description: "The login server of the container registry (`<azurecr_name>.azurecr.io`).",
			},
			"creation_mode": schema.StringAttribute{
				Computed:    true,
				Description: "How the connection was created: `Manual` (with `credentials`) or `Automatic`.",
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme and parameters.",
			},
		},
		Blocks: map[string]schema.Block{
			"credentials": schema.ListNestedBlock{
				Description: "Service principal credentials for a manually created `ServicePrincipal` or `WorkloadIdentityFederation` connection. Omit the block to let Azure DevOps create the service principal automatically.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(1),
				},
				PlanModifiers: []planmodifier.List{
					seAzureCRCredentialsReplace(),
				},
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
							Default:     seAzureCRDefaultString(""),
							Description: "The service principal key. The service never returns it.",
						},
						"serviceprincipalcertificate": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     seAzureCRDefaultString(""),
							Description: "The service principal certificate. The service never returns it.",
						},
					},
				},
			},
		},
	}
}

// ── State model ───────────────────────────────────────────────────────────────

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
