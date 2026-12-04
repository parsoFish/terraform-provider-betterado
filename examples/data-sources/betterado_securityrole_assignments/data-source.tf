# List who holds which role on the service connections of a project
data "betterado_project" "example" {
  name = "example-project"
}

data "betterado_securityrole_assignments" "endpoints" {
  scope       = "distributedtask.serviceendpointrole"
  resource_id = data.betterado_project.example.id
}

output "endpoint_role_holders" {
  value = [
    for a in data.betterado_securityrole_assignments.endpoints.assignments :
    "${a.identity_display_name}: ${a.role_name} (${a.access})"
  ]
}
