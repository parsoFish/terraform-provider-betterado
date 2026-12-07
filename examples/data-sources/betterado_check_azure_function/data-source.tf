data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_check_azure_function" "example" {
  project_id = data.betterado_project.example.id
  id         = "42"
}

output "function_url" {
  value = data.betterado_check_azure_function.example.function_url
}
