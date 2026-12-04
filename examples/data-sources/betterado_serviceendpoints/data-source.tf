data "betterado_project" "example" {
  name = "Example Project"
}

# Every service endpoint of the project.
data "betterado_serviceendpoints" "all" {
  project_id = data.betterado_project.example.id
}

# Only the generic service endpoints that are owned by the library and the
# caller can use.
data "betterado_serviceendpoints" "generic" {
  project_id     = data.betterado_project.example.id
  type           = "generic"
  owner          = "library"
  action_filter  = "use"
  include_failed = true
}

output "generic_endpoint_names" {
  value = [for e in data.betterado_serviceendpoints.generic.endpoints : e.name]
}
