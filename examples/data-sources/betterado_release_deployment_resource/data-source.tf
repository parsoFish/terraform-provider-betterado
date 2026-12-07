data "betterado_project" "example" {
  name = "MyProject"
}

# The deployment tracking record of deployment resource 7, as the service returns it (JSON).
data "betterado_release_deployment_resource" "example" {
  project_id  = data.betterado_project.example.id
  resource_id = 7
}

output "deployment_resource" {
  value = jsondecode(data.betterado_release_deployment_resource.example.json_content)
}
