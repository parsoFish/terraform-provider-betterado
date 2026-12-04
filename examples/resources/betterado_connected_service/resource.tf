data "betterado_project" "example" {
  name = "ExampleProject"
}

# Azure DevOps serves no delete for a connected service: destroying this
# resource only removes it from the Terraform state, and the service is removed
# with its project.
resource "betterado_connected_service" "example" {
  project_id      = data.betterado_project.example.id
  name            = "example-service"
  kind            = "custom"
  friendly_name   = "Example service"
  description     = "A legacy connected service"
  service_uri     = "https://service.example.com"
  credentials_xml = var.credentials_xml
}

variable "credentials_xml" {
  type      = string
  sensitive = true
}
