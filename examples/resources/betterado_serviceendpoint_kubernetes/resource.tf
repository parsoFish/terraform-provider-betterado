resource "betterado_project" "example" {
  name = "Example Project"
}

# Service account credentials.
resource "betterado_serviceendpoint_kubernetes" "service_account" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Kubernetes (service account)"
  apiserver_url         = "https://example-cluster.hcp.westeurope.azmk8s.io"
  authorization_type    = "ServiceAccount"

  service_account {
    token   = "service-account-token"
    ca_cert = "service-account-ca-cert"
  }
}

# Azure subscription credentials with a service principal.
resource "betterado_serviceendpoint_kubernetes" "azure" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Kubernetes (Azure subscription)"
  apiserver_url         = "https://example-cluster.hcp.westeurope.azmk8s.io"
  authorization_type    = "AzureSubscription"

  azure_subscription {
    subscription_id     = "00000000-0000-0000-0000-000000000000"
    subscription_name   = "Example Subscription"
    tenant_id           = "00000000-0000-0000-0000-000000000001"
    resourcegroup_id    = "example-rg"
    cluster_name        = "example-cluster"
    namespace           = "default"
    spn_id              = "00000000-0000-0000-0000-000000000002"
    spn_key             = "service-principal-key"
    spn_creation_method = "Manual"
  }
}
