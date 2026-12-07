package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointAzureDevOpsWorkloadIdentityResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointAzureDevOpsWorkloadIdentityResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointAzureDevOpsWorkloadIdentityResource)(nil)
)

const (
	// serviceEndpointWorkloadIdentityType is the endpoint type of an Azure DevOps
	// service connection that federates a workload identity (not AZDOAPI, which
	// betterado_serviceendpoint_azuredevops sends).
	serviceEndpointWorkloadIdentityType   = "workloadidentityuser"
	serviceEndpointWorkloadIdentityScheme = "WorkloadIdentityFederation"
	// serviceEndpointWorkloadIdentityDefaultURL is the server URL the endpoint type defaults to.
	serviceEndpointWorkloadIdentityDefaultURL = "https://dev.azure.com/"

	serviceEndpointWorkloadIdentityDataObjectID          = "objectId"
	serviceEndpointWorkloadIdentityDataSubjectDescriptor = "subjectDescriptor"
	serviceEndpointWorkloadIdentityDataSubscriptionID    = "subscriptionId"
	serviceEndpointWorkloadIdentityDataSubscriptionName  = "subscriptionName"
	serviceEndpointWorkloadIdentityDataIsDraft           = "isDraft"
	serviceEndpointWorkloadIdentityDataPrincipalType     = "workloadIdentityFederationServicePrincipalType"
	serviceEndpointWorkloadIdentityDataManagedIdentity   = "managedIdentityResourceId"
	serviceEndpointWorkloadIdentityDataAutoFICFailed     = "isAutoFICCreationFailed"
	serviceEndpointWorkloadIdentityDataDraftState        = "federatedCredentialDraftState"

	serviceEndpointWorkloadIdentityParamClientID   = "serviceprincipalid"
	serviceEndpointWorkloadIdentityParamTenantID   = "tenantid"
	serviceEndpointWorkloadIdentityParamSubject    = "workloadIdentityFederationSubject"
	serviceEndpointWorkloadIdentityParamIssuer     = "workloadIdentityFederationIssuer"
	serviceEndpointWorkloadIdentityParamIssuerType = "workloadIdentityFederationIssuerType"
)

// ServiceEndpointAzureDevOpsWorkloadIdentityResource is the
// terraform-plugin-framework implementation of
// betterado_serviceendpoint_azuredevops_workload_identity.
type ServiceEndpointAzureDevOpsWorkloadIdentityResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAzureDevOpsWorkloadIdentityResource is the constructor for the framework provider.
func NewServiceEndpointAzureDevOpsWorkloadIdentityResource() resource.Resource {
	return &ServiceEndpointAzureDevOpsWorkloadIdentityResource{}
}

type serviceEndpointWorkloadIdentityModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	ObjectID            types.String `tfsdk:"object_id"`
	SubjectDescriptor   types.String `tfsdk:"subject_descriptor"`
	SubscriptionID      types.String `tfsdk:"subscription_id"`
	SubscriptionName    types.String `tfsdk:"subscription_name"`
	ServicePrincipalID  types.String `tfsdk:"service_principal_id"`
	TenantID            types.String `tfsdk:"tenant_id"`

	IsDraft                   types.Bool   `tfsdk:"is_draft"`
	ServicePrincipalType      types.String `tfsdk:"workload_identity_federation_service_principal_type"`
	ManagedIdentityResourceID types.String `tfsdk:"managed_identity_resource_id"`
	IsAutoFICCreationFailed   types.Bool   `tfsdk:"is_auto_fic_creation_failed"`
	FederatedCredentialState  types.String `tfsdk:"federated_credential_draft_state"`
	FederationSubject         types.String `tfsdk:"workload_identity_federation_subject"`
	FederationIssuer          types.String `tfsdk:"workload_identity_federation_issuer"`
	FederationIssuerType      types.String `tfsdk:"workload_identity_federation_issuer_type"`
	Authorization             types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azuredevops_workload_identity"
}

// serviceEndpointWorkloadIdentityForceNew is the attribute shape of a value the
// service accepts on create only ("updatesNotAllowed") and may fill in itself.
func serviceEndpointWorkloadIdentityForceNew(description string, extra ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description,
		// UseStateForUnknown first, so a value the service filled in is not a change.
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
		Validators:    extra,
	}
}

func serviceEndpointWorkloadIdentityComputed(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func serviceEndpointWorkloadIdentityComputedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Azure DevOps Service Connection that authenticates to Azure DevOps with workload identity federation (endpoint type `workloadidentityuser`). To connect to Azure DevOps with a personal access token, use `betterado_serviceendpoint_azuredevops`.",
		Attributes: map[string]schema.Attribute{
			"id":                    se27IDAttribute(),
			"project_id":            se27ProjectIDAttribute(),
			"service_endpoint_name": se27NameAttribute(),
			"description":           se27DescriptionAttribute(),
			"url": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointWorkloadIdentityDefaultURL),
				Description: "The URL of the Azure DevOps server. Defaults to " + serviceEndpointWorkloadIdentityDefaultURL + ".",
				Validators: []validator.String{
					stringvalidator.RegexMatches(se27HTTPURLRegexp, "must be an http or https URL"),
				},
			},
			"object_id": schema.StringAttribute{
				Required:      true,
				Description:   "The object ID of the workload identity (an Enterprise Application or a user-assigned managed identity). Changing it replaces the service connection.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    se27NonBlankValidators(),
			},
			"subject_descriptor": serviceEndpointWorkloadIdentityForceNew(
				"The Azure DevOps subject descriptor of the Azure DevOps user that is the workload identity. Changing it replaces the service connection.",
			),
			"subscription_id": serviceEndpointWorkloadIdentityForceNew(
				"The ID of the Azure subscription. Changing it replaces the service connection.",
			),
			"subscription_name": serviceEndpointWorkloadIdentityForceNew(
				"The name of the Azure subscription. Changing it replaces the service connection.",
			),
			"service_principal_id": schema.StringAttribute{
				Required:    true,
				Description: "The client ID of the workload identity.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(se27UUIDRegexp, "must be a client ID (a UUID)"),
				},
			},
			"tenant_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the Microsoft Entra tenant.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(se27UUIDRegexp, "must be a tenant ID (a UUID)"),
				},
			},
			"is_draft": serviceEndpointWorkloadIdentityComputedBool("Whether the service connection is a draft, created without every detail it needs."),
			"workload_identity_federation_service_principal_type": serviceEndpointWorkloadIdentityComputed("The type of the workload identity: `Application` or `ManagedIdentity`."),
			"managed_identity_resource_id":                        serviceEndpointWorkloadIdentityComputed("The Azure resource ID of the user-assigned managed identity behind the workload identity, filled in by the service."),
			"is_auto_fic_creation_failed":                         serviceEndpointWorkloadIdentityComputedBool("Whether the automatic creation of the federated identity credential failed and it must be created by hand."),
			"federated_credential_draft_state":                    serviceEndpointWorkloadIdentityComputed("The validation state of a connection that waits for a federated credential, for example `actionRequired`."),
			"workload_identity_federation_subject":                serviceEndpointWorkloadIdentityComputed("The subject of the federated credential to create on the workload identity."),
			"workload_identity_federation_issuer":                 serviceEndpointWorkloadIdentityComputed("The issuer of the federated credential to create on the workload identity."),
			"workload_identity_federation_issuer_type":            serviceEndpointWorkloadIdentityComputed("The type of the issuer of the federated credential."),
			"authorization":                                       se27AuthorizationAttribute(),
		},
	}
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = se27ConfigureResource(req, resp)
}

// serviceEndpointWorkloadIdentityApplyComputed sets the attributes only the
// service controls from a response, a write's own or a read's: the response's
// value wins, then the known value already held.
func serviceEndpointWorkloadIdentityApplyComputed(state serviceEndpointWorkloadIdentityModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointWorkloadIdentityModel, error) {
	var err error
	data := func(prior types.String, key string) types.String {
		v, ok := se27ResponseData(ep, key)
		return se27ComputedString(prior, v, ok)
	}
	state.ServicePrincipalType = data(state.ServicePrincipalType, serviceEndpointWorkloadIdentityDataPrincipalType)
	state.ManagedIdentityResourceID = data(state.ManagedIdentityResourceID, serviceEndpointWorkloadIdentityDataManagedIdentity)
	state.FederatedCredentialState = data(state.FederatedCredentialState, serviceEndpointWorkloadIdentityDataDraftState)

	v, ok := se27ResponseData(ep, serviceEndpointWorkloadIdentityDataIsDraft)
	if state.IsDraft, err = se27ComputedBool(state.IsDraft, v, ok, serviceEndpointWorkloadIdentityDataIsDraft); err != nil {
		return state, err
	}
	v, ok = se27ResponseData(ep, serviceEndpointWorkloadIdentityDataAutoFICFailed)
	if state.IsAutoFICCreationFailed, err = se27ComputedBool(state.IsAutoFICCreationFailed, v, ok, serviceEndpointWorkloadIdentityDataAutoFICFailed); err != nil {
		return state, err
	}

	param := func(prior types.String, key string) types.String {
		v, ok := se27ResponseParam(ep, key)
		return se27ComputedString(prior, v, ok)
	}
	state.FederationSubject = param(state.FederationSubject, serviceEndpointWorkloadIdentityParamSubject)
	state.FederationIssuer = param(state.FederationIssuer, serviceEndpointWorkloadIdentityParamIssuer)
	state.FederationIssuerType = param(state.FederationIssuerType, serviceEndpointWorkloadIdentityParamIssuerType)
	state.Authorization = se27AuthMap(serviceEndpointWorkloadIdentityScheme)
	return state, nil
}

func serviceEndpointWorkloadIdentityOps() se27Ops[serviceEndpointWorkloadIdentityModel] {
	return se27Ops[serviceEndpointWorkloadIdentityModel]{
		Build: func(m serviceEndpointWorkloadIdentityModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
			return se27BuildEndpoint(se27EndpointSpec{
				ProjectID:   m.ProjectID.ValueString(),
				Name:        m.ServiceEndpointName.ValueString(),
				Description: m.Description.ValueString(),
				Type:        serviceEndpointWorkloadIdentityType,
				URL:         m.URL.ValueString(),
				Scheme:      serviceEndpointWorkloadIdentityScheme,
				AuthParams: map[string]string{
					serviceEndpointWorkloadIdentityParamClientID: m.ServicePrincipalID.ValueString(),
					serviceEndpointWorkloadIdentityParamTenantID: m.TenantID.ValueString(),
				},
				Data: map[string]string{
					serviceEndpointWorkloadIdentityDataObjectID:          m.ObjectID.ValueString(),
					serviceEndpointWorkloadIdentityDataSubjectDescriptor: m.SubjectDescriptor.ValueString(),
					serviceEndpointWorkloadIdentityDataSubscriptionID:    m.SubscriptionID.ValueString(),
					serviceEndpointWorkloadIdentityDataSubscriptionName:  m.SubscriptionName.ValueString(),
				},
			}, id)
		},
		FromWrite: func(plan serviceEndpointWorkloadIdentityModel, written *serviceendpoint.ServiceEndpoint) (serviceEndpointWorkloadIdentityModel, error) {
			state := plan
			// Writable values the plan holds stand; an unknown takes the response's value.
			v, ok := se27ResponseData(written, serviceEndpointWorkloadIdentityDataSubjectDescriptor)
			state.SubjectDescriptor = se27FillUnknown(plan.SubjectDescriptor, v, ok)
			v, ok = se27ResponseData(written, serviceEndpointWorkloadIdentityDataSubscriptionID)
			state.SubscriptionID = se27FillUnknown(plan.SubscriptionID, v, ok)
			v, ok = se27ResponseData(written, serviceEndpointWorkloadIdentityDataSubscriptionName)
			state.SubscriptionName = se27FillUnknown(plan.SubscriptionName, v, ok)
			return serviceEndpointWorkloadIdentityApplyComputed(state, written)
		},
		Refresh: func(state serviceEndpointWorkloadIdentityModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointWorkloadIdentityModel, error) {
			if ep.Name != nil {
				state.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			if ep.Description != nil {
				state.Description = types.StringValue(*ep.Description)
			}
			if ep.Url != nil {
				state.URL = types.StringValue(*ep.Url)
			}
			v, ok := se27ResponseData(ep, serviceEndpointWorkloadIdentityDataObjectID)
			state.ObjectID = se27ReadString(state.ObjectID, v, ok)
			v, ok = se27ResponseData(ep, serviceEndpointWorkloadIdentityDataSubjectDescriptor)
			state.SubjectDescriptor = se27ComputedString(state.SubjectDescriptor, v, ok)
			v, ok = se27ResponseData(ep, serviceEndpointWorkloadIdentityDataSubscriptionID)
			state.SubscriptionID = se27ComputedString(state.SubscriptionID, v, ok)
			v, ok = se27ResponseData(ep, serviceEndpointWorkloadIdentityDataSubscriptionName)
			state.SubscriptionName = se27ComputedString(state.SubscriptionName, v, ok)
			v, ok = se27ResponseParam(ep, serviceEndpointWorkloadIdentityParamClientID)
			state.ServicePrincipalID = se27ReadString(state.ServicePrincipalID, v, ok)
			v, ok = se27ResponseParam(ep, serviceEndpointWorkloadIdentityParamTenantID)
			state.TenantID = se27ReadString(state.TenantID, v, ok)
			return serviceEndpointWorkloadIdentityApplyComputed(state, ep)
		},
		Key: func(m serviceEndpointWorkloadIdentityModel) (string, string) {
			return m.ID.ValueString(), m.ProjectID.ValueString()
		},
		SetID: func(m serviceEndpointWorkloadIdentityModel, id string) serviceEndpointWorkloadIdentityModel {
			m.ID = types.StringValue(id)
			return m
		},
	}
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	serviceEndpointWorkloadIdentityOps().create(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	serviceEndpointWorkloadIdentityOps().read(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	serviceEndpointWorkloadIdentityOps().update(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	serviceEndpointWorkloadIdentityOps().remove(ctx, r.client, req, resp)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). Every attribute is returned by the service, so none is lost on import.
func (r *ServiceEndpointAzureDevOpsWorkloadIdentityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
