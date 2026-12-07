# Every definition of one service type.
data "betterado_location_service_definitions" "git" {
  service_type = "git"
}

# One definition.
data "betterado_location_service_definitions" "one" {
  service_type = "ExampleWidgets"
  identifier   = "00000000-0000-0000-0000-000000000000"
}

output "git_locations" {
  value = data.betterado_location_service_definitions.git.definitions[*].location_mappings
}
