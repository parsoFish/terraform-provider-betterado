package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// serviceEndpointWorkloadIdentityType is the endpoint type of an Azure DevOps
	// service connection that federates a workload identity (not AZDOAPI, the
	// personal access token type).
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

// NewServiceEndpointAzureDevOpsWorkloadIdentityResource returns the betterado_serviceendpoint_azuredevops_workload_identity resource.
func NewServiceEndpointAzureDevOpsWorkloadIdentityResource() resource.Resource {
	return newEndpointResource(serviceEndpointAzureDevOpsWorkloadIdentitySpec())
}

// NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource returns the betterado_serviceendpoint_azuredevops_workload_identity data source.
func NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointAzureDevOpsWorkloadIdentitySpec())
}

func serviceEndpointAzureDevOpsWorkloadIdentitySpec() endpointSpec {
	return endpointSpec{
		TypeName:        "azuredevops_workload_identity",
		EndpointType:    serviceEndpointWorkloadIdentityType,
		Description:     "Manages an Azure DevOps Service Connection that authenticates to Azure DevOps with workload identity federation (endpoint type `workloadidentityuser`). To connect to Azure DevOps with a personal access token, use `betterado_serviceendpoint_runpipeline`.",
		DataDescription: "Use this data source to access information about an existing Azure DevOps Service Connection that uses workload identity federation (endpoint type `workloadidentityuser`).",
		Common:          modernCommon(),
		Style:           modernStyle(),
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(serviceEndpointWorkloadIdentityDefaultURL),
				Description: "The URL of the Azure DevOps server. Defaults to " + serviceEndpointWorkloadIdentityDefaultURL + ".",
				Validators: []validator.String{
					stringvalidator.RegexMatches(httpURLRegexp, "must be an http or https URL"),
				},
			},
			"object_id": rschema.StringAttribute{
				Required:      true,
				Description:   "The object ID of the workload identity (an Enterprise Application or a user-assigned managed identity). Changing it replaces the service connection.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    nonBlankValidators(),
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
			"service_principal_id": rschema.StringAttribute{
				Required:    true,
				Description: "The client ID of the workload identity.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"tenant_id": rschema.StringAttribute{
				Required:    true,
				Description: "The ID of the Microsoft Entra tenant.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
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
		},
		DataAttributes: map[string]dschema.Attribute{
			"url":                  dataString("The URL of the endpoint."),
			"object_id":            dataString("The object ID of the workload identity."),
			"subject_descriptor":   dataString("The Azure DevOps subject descriptor of the workload identity."),
			"subscription_id":      dataString("The ID of the Azure subscription."),
			"subscription_name":    dataString("The name of the Azure subscription."),
			"service_principal_id": dataString("The client ID of the workload identity."),
			"tenant_id":            dataString("The ID of the Microsoft Entra tenant."),
			"is_draft":             dataBool("Whether the service connection is a draft."),
			"workload_identity_federation_service_principal_type": dataString("The type of the workload identity: `Application` or `ManagedIdentity`."),
			"managed_identity_resource_id":                        dataString("The Azure resource ID of the user-assigned managed identity behind the workload identity."),
			"is_auto_fic_creation_failed":                         dataBool("Whether the automatic creation of the federated identity credential failed."),
			"federated_credential_draft_state":                    dataString("The validation state of a connection that waits for a federated credential."),
			"workload_identity_federation_subject":                dataString("The subject of the federated credential."),
			"workload_identity_federation_issuer":                 dataString("The issuer of the federated credential."),
			"workload_identity_federation_issuer_type":            dataString("The type of the issuer of the federated credential."),
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			return modernWire(plan.str("url").ValueString(), serviceEndpointWorkloadIdentityScheme, map[string]string{
				serviceEndpointWorkloadIdentityParamClientID: plan.str("service_principal_id").ValueString(),
				serviceEndpointWorkloadIdentityParamTenantID: plan.str("tenant_id").ValueString(),
			}, map[string]string{
				serviceEndpointWorkloadIdentityDataObjectID:          plan.str("object_id").ValueString(),
				serviceEndpointWorkloadIdentityDataSubjectDescriptor: plan.str("subject_descriptor").ValueString(),
				serviceEndpointWorkloadIdentityDataSubscriptionID:    plan.str("subscription_id").ValueString(),
				serviceEndpointWorkloadIdentityDataSubscriptionName:  plan.str("subscription_name").ValueString(),
			}), nil
		},
		WriteState: func(_ context.Context, plan, _ endpointValues, written *serviceendpoint.ServiceEndpoint, _ endpointWire) (endpointValues, error) {
			state := plan
			// Writable values the plan holds stand; an unknown takes the response's value.
			v, ok := responseData(written, serviceEndpointWorkloadIdentityDataSubjectDescriptor)
			state = state.with("subject_descriptor", filledWhenUnknown(plan.str("subject_descriptor"), v, ok))
			v, ok = responseData(written, serviceEndpointWorkloadIdentityDataSubscriptionID)
			state = state.with("subscription_id", filledWhenUnknown(plan.str("subscription_id"), v, ok))
			v, ok = responseData(written, serviceEndpointWorkloadIdentityDataSubscriptionName)
			state = state.with("subscription_name", filledWhenUnknown(plan.str("subscription_name"), v, ok))
			return serviceEndpointWorkloadIdentityApplyComputed(state, written)
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			v, ok := responseData(ep, serviceEndpointWorkloadIdentityDataObjectID)
			state = state.with("object_id", keptUnlessReturned(state.str("object_id"), v, ok))
			v, ok = responseData(ep, serviceEndpointWorkloadIdentityDataSubjectDescriptor)
			state = state.with("subject_descriptor", computedFromResponse(state.str("subject_descriptor"), v, ok))
			v, ok = responseData(ep, serviceEndpointWorkloadIdentityDataSubscriptionID)
			state = state.with("subscription_id", computedFromResponse(state.str("subscription_id"), v, ok))
			v, ok = responseData(ep, serviceEndpointWorkloadIdentityDataSubscriptionName)
			state = state.with("subscription_name", computedFromResponse(state.str("subscription_name"), v, ok))
			v, ok = responseParam(ep, serviceEndpointWorkloadIdentityParamClientID)
			state = state.with("service_principal_id", keptUnlessReturned(state.str("service_principal_id"), v, ok))
			v, ok = responseParam(ep, serviceEndpointWorkloadIdentityParamTenantID)
			state = state.with("tenant_id", keptUnlessReturned(state.str("tenant_id"), v, ok))
			state, err := serviceEndpointWorkloadIdentityApplyComputed(state, ep)
			if err != nil {
				diags.AddError("Error reading service endpoint", err.Error())
			}
			return state, diags
		},
		// A draft connection, waiting for its federated credential, is not ready and
		// is listed by name only when asked.
		DataIncludeFailed: true,
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			isDraft, err := serviceEndpointWorkloadIdentityDataBool(ep, serviceEndpointWorkloadIdentityDataIsDraft)
			if err != nil {
				diags.AddError("Error reading service endpoint", err.Error())
				return config, diags
			}
			autoFICFailed, err := serviceEndpointWorkloadIdentityDataBool(ep, serviceEndpointWorkloadIdentityDataAutoFICFailed)
			if err != nil {
				diags.AddError("Error reading service endpoint", err.Error())
				return config, diags
			}
			return config.
				with("object_id", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataObjectID)).
				with("subject_descriptor", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubjectDescriptor)).
				with("subscription_id", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubscriptionID)).
				with("subscription_name", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubscriptionName)).
				with("workload_identity_federation_service_principal_type", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataPrincipalType)).
				with("managed_identity_resource_id", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataManagedIdentity)).
				with("federated_credential_draft_state", endpointDataValue(ep, serviceEndpointWorkloadIdentityDataDraftState)).
				with("service_principal_id", endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamClientID)).
				with("tenant_id", endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamTenantID)).
				with("workload_identity_federation_subject", endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamSubject)).
				with("workload_identity_federation_issuer", endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamIssuer)).
				with("workload_identity_federation_issuer_type", endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamIssuerType)).
				with("is_draft", isDraft).
				with("is_auto_fic_creation_failed", autoFICFailed), diags
		},
	}
}

// serviceEndpointWorkloadIdentityApplyComputed sets the attributes only the
// service controls from a response, a write's own or a read's: the response's
// value wins, then the known value already held.
func serviceEndpointWorkloadIdentityApplyComputed(state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, error) {
	data := func(prior types.String, key string) types.String {
		v, ok := responseData(ep, key)
		return computedFromResponse(prior, v, ok)
	}
	state = state.
		with("workload_identity_federation_service_principal_type", data(state.str("workload_identity_federation_service_principal_type"), serviceEndpointWorkloadIdentityDataPrincipalType)).
		with("managed_identity_resource_id", data(state.str("managed_identity_resource_id"), serviceEndpointWorkloadIdentityDataManagedIdentity)).
		with("federated_credential_draft_state", data(state.str("federated_credential_draft_state"), serviceEndpointWorkloadIdentityDataDraftState))

	v, ok := responseData(ep, serviceEndpointWorkloadIdentityDataIsDraft)
	isDraft, err := computedBoolFromResponse(state.boolean("is_draft"), v, ok, serviceEndpointWorkloadIdentityDataIsDraft)
	if err != nil {
		return state, err
	}
	state = state.with("is_draft", isDraft)
	v, ok = responseData(ep, serviceEndpointWorkloadIdentityDataAutoFICFailed)
	autoFICFailed, err := computedBoolFromResponse(state.boolean("is_auto_fic_creation_failed"), v, ok, serviceEndpointWorkloadIdentityDataAutoFICFailed)
	if err != nil {
		return state, err
	}
	state = state.with("is_auto_fic_creation_failed", autoFICFailed)

	param := func(prior types.String, key string) types.String {
		v, ok := responseParam(ep, key)
		return computedFromResponse(prior, v, ok)
	}
	return state.
		with("workload_identity_federation_subject", param(state.str("workload_identity_federation_subject"), serviceEndpointWorkloadIdentityParamSubject)).
		with("workload_identity_federation_issuer", param(state.str("workload_identity_federation_issuer"), serviceEndpointWorkloadIdentityParamIssuer)).
		with("workload_identity_federation_issuer_type", param(state.str("workload_identity_federation_issuer_type"), serviceEndpointWorkloadIdentityParamIssuerType)).
		with(attrEndpointAuth, authorizationMap(context.Background(), serviceEndpointWorkloadIdentityScheme)), nil
}

// serviceEndpointWorkloadIdentityForceNew is the attribute shape of a value the
// service accepts on create only ("updatesNotAllowed") and may fill in itself.
func serviceEndpointWorkloadIdentityForceNew(description string, extra ...validator.String) rschema.StringAttribute {
	return rschema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description,
		// UseStateForUnknown first, so a value the service filled in is not a change.
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
		Validators:    extra,
	}
}

func serviceEndpointWorkloadIdentityComputed(description string) rschema.StringAttribute {
	return rschema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func serviceEndpointWorkloadIdentityComputedBool(description string) rschema.BoolAttribute {
	return rschema.BoolAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// serviceEndpointWorkloadIdentityDataBool reads a boolean the service returns
// as a string; absent is false, anything else that is not a boolean is an error.
func serviceEndpointWorkloadIdentityDataBool(ep *serviceendpoint.ServiceEndpoint, key string) (types.Bool, error) {
	v, ok := responseData(ep, key)
	if !ok || v == "" {
		return types.BoolValue(false), nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return types.BoolNull(), fmt.Errorf("the service returned %q for %s, which is not a boolean", v, key)
	}
	return types.BoolValue(b), nil
}
