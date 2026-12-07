data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_source_branches" "example" {
  project_id    = data.betterado_project.example.id
  provider_name = "TfsGit"
  repository    = "11111111-1111-1111-1111-111111111111"
}

output "branches" {
  value = data.betterado_build_source_branches.example.branches
}
