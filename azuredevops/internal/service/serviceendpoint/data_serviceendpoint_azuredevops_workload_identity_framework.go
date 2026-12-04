package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*ServiceEndpointAzureDevOpsWorkloadIdentityDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*ServiceEndpointAzureDevOpsWorkloadIdentityDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointAzureDevOpsWorkloadIdentityDataSource)(nil)
)

// ServiceEndpointAzureDevOpsWorkloadIdentityDataSource is the
// terraform-plugin-framework implementation of the
// betterado_serviceendpoint_azuredevops_workload_identity data source.
type ServiceEndpointAzureDevOpsWorkloadIdentityDataSource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource is the constructor for the framework provider.
func NewServiceEndpointAzureDevOpsWorkloadIdentityDataSource() datasource.DataSource {
	return &ServiceEndpointAzureDevOpsWorkloadIdentityDataSource{}
}

type serviceEndpointWorkloadIdentityDataModel struct {
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointID   types.String `tfsdk:"service_endpoint_id"`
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

func (d *ServiceEndpointAzureDevOpsWorkloadIdentityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_azuredevops_workload_identity"
}

func (d *ServiceEndpointAzureDevOpsWorkloadIdentityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) dsschema.Attribute {
		return dsschema.StringAttribute{Computed: true, Description: description}
	}
	boolean := func(description string) dsschema.Attribute {
		return dsschema.BoolAttribute{Computed: true, Description: description}
	}
	resp.Schema = dsschema.Schema{
		Description: "Use this data source to access information about an existing Azure DevOps Service Connection that uses workload identity federation (endpoint type `workloadidentityuser`).",
		Attributes: se27DataAttributes(map[string]dsschema.Attribute{
			"url":                  str("The URL of the endpoint."),
			"object_id":            str("The object ID of the workload identity."),
			"subject_descriptor":   str("The Azure DevOps subject descriptor of the workload identity."),
			"subscription_id":      str("The ID of the Azure subscription."),
			"subscription_name":    str("The name of the Azure subscription."),
			"service_principal_id": str("The client ID of the workload identity."),
			"tenant_id":            str("The ID of the Microsoft Entra tenant."),
			"is_draft":             boolean("Whether the service connection is a draft."),
			"workload_identity_federation_service_principal_type": str("The type of the workload identity: `Application` or `ManagedIdentity`."),
			"managed_identity_resource_id":                        str("The Azure resource ID of the user-assigned managed identity behind the workload identity."),
			"is_auto_fic_creation_failed":                         boolean("Whether the automatic creation of the federated identity credential failed."),
			"federated_credential_draft_state":                    str("The validation state of a connection that waits for a federated credential."),
			"workload_identity_federation_subject":                str("The subject of the federated credential."),
			"workload_identity_federation_issuer":                 str("The issuer of the federated credential."),
			"workload_identity_federation_issuer_type":            str("The type of the issuer of the federated credential."),
		}),
	}
}

func (d *ServiceEndpointAzureDevOpsWorkloadIdentityDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return serviceEndpointLookupValidators()
}

func (d *ServiceEndpointAzureDevOpsWorkloadIdentityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

// serviceEndpointWorkloadIdentityDataBool reads a boolean the service returns
// as a string; absent is false, anything else that is not a boolean is an error.
func serviceEndpointWorkloadIdentityDataBool(ep *serviceendpoint.ServiceEndpoint, key string) (types.Bool, error) {
	v, ok := se27ResponseData(ep, key)
	if !ok || v == "" {
		return types.BoolValue(false), nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return types.BoolNull(), fmt.Errorf("the service returned %q for %s, which is not a boolean", v, key)
	}
	return types.BoolValue(b), nil
}

func serviceEndpointWorkloadIdentityDataOps() se27DataOps[serviceEndpointWorkloadIdentityDataModel] {
	return se27DataOps[serviceEndpointWorkloadIdentityDataModel]{
		Type: serviceEndpointWorkloadIdentityType,
		// A draft connection, waiting for its federated credential, is not ready and
		// is listed by name only when asked.
		IncludeFailed: true,
		Lookup: func(m serviceEndpointWorkloadIdentityDataModel) (string, types.String, types.String) {
			return m.ProjectID.ValueString(), m.ServiceEndpointID, m.ServiceEndpointName
		},
		Fill: func(m serviceEndpointWorkloadIdentityDataModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointWorkloadIdentityDataModel, error) {
			var err error
			m.ServiceEndpointID = types.StringValue(ep.Id.String())
			m.ServiceEndpointName = endpointString(ep.Name)
			m.Description = endpointString(ep.Description)
			m.URL = endpointString(ep.Url)
			m.ObjectID = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataObjectID)
			m.SubjectDescriptor = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubjectDescriptor)
			m.SubscriptionID = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubscriptionID)
			m.SubscriptionName = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataSubscriptionName)
			m.ServicePrincipalType = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataPrincipalType)
			m.ManagedIdentityResourceID = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataManagedIdentity)
			m.FederatedCredentialState = endpointDataValue(ep, serviceEndpointWorkloadIdentityDataDraftState)
			m.ServicePrincipalID = endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamClientID)
			m.TenantID = endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamTenantID)
			m.FederationSubject = endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamSubject)
			m.FederationIssuer = endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamIssuer)
			m.FederationIssuerType = endpointAuthParam(ep, serviceEndpointWorkloadIdentityParamIssuerType)
			if m.IsDraft, err = serviceEndpointWorkloadIdentityDataBool(ep, serviceEndpointWorkloadIdentityDataIsDraft); err != nil {
				return m, err
			}
			if m.IsAutoFICCreationFailed, err = serviceEndpointWorkloadIdentityDataBool(ep, serviceEndpointWorkloadIdentityDataAutoFICFailed); err != nil {
				return m, err
			}
			m.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return m, nil
		},
	}
}

func (d *ServiceEndpointAzureDevOpsWorkloadIdentityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	serviceEndpointWorkloadIdentityDataOps().read(ctx, d.client, req, resp)
}
