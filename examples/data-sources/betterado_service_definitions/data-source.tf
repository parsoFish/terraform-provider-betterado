# List every service definition of the location service
data "betterado_service_definitions" "all" {}

# List the definitions of one service type
data "betterado_service_definitions" "git" {
  service_type = "git"
}

output "git_definition_count" {
  value = length(data.betterado_service_definitions.git.definitions)
}
