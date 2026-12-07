data "betterado_project" "example" {
  name = "Example Project"
}

# Every service endpoint of the project.
data "betterado_serviceendpoints" "all" {
  project_id = data.betterado_project.example.id
}

# Only the generic service endpoints that the caller can use. type cannot be
# combined with owner.
data "betterado_serviceendpoints" "generic" {
  project_id     = data.betterado_project.example.id
  type           = "generic"
  action_filter  = "use"
  include_failed = true
}

# Only the service endpoints that are owned by the library.
data "betterado_serviceendpoints" "library" {
  project_id = data.betterado_project.example.id
  owner      = "library"
}

output "generic_endpoint_names" {
  value = [for e in data.betterado_serviceendpoints.generic.endpoints : e.name]
}
