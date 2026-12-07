data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_advanced_security_project_enablement" "example" {
  project_id = data.betterado_project.example.id
}

output "code_security_on_create" {
  value = data.betterado_advanced_security_project_enablement.example.enable_code_security_on_create
}
