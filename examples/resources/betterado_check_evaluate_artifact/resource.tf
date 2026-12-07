data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_serviceendpoint_dockerregistry" "example" {
  project_id            = data.betterado_project.example.id
  service_endpoint_name = "example-registry"
  docker_username       = "example"
  docker_password       = var.registry_password
  registry_type         = "DockerHub"
}

# Only images from the allowed registry may be deployed.
resource "betterado_check_evaluate_artifact" "example" {
  project_id           = data.betterado_project.example.id
  target_resource_id   = betterado_serviceendpoint_dockerregistry.example.id
  target_resource_type = "endpoint"
  display_name         = "Allowed registries"

  policy_content = <<-REGO
    allowlist = {
      "registry.example.com"
    }

    checkregistries[errors] {
      resourceUri := values[index].image.resourceUri
      registry := fetchRegistry(resourceUri)
      not allowlist[registry]
      errors := sprintf("%s: source registry not permitted", [resourceUri])
    }

    fetchRegistry(uri) = reg {
      out := regex.find_n("//.*/", uri, 1)
      reg = trim(out[0], "/")
    }
  REGO
}

variable "registry_password" {
  type      = string
  sensitive = true
}
