package serviceendpoint

// Shared enum types for the framework service endpoint resources: the string enums
// used by the AzureRM / AzureCR resources' auth-scheme handling.

type EndpointAuthenticationScheme string

const (
	ServicePrincipal           EndpointAuthenticationScheme = "ServicePrincipal"
	ManagedServiceIdentity     EndpointAuthenticationScheme = "ManagedServiceIdentity"
	WorkloadIdentityFederation EndpointAuthenticationScheme = "WorkloadIdentityFederation"
	PublishProfile             EndpointAuthenticationScheme = "PublishProfile"
)

type EndpointCreationMode string

const (
	Automatic EndpointCreationMode = "Automatic"
	Manual    EndpointCreationMode = "Manual"
)
