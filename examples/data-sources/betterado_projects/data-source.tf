data "betterado_projects" "example" {
  state = "wellFormed"
}

output "project_names" {
  value = [for p in data.betterado_projects.example.projects : p.name]
}

output "project_visibility" {
  value = { for p in data.betterado_projects.example.projects : p.name => p.visibility }
}
