data "betterado_project" "example" {
  name = "my-project"
}

# By path, for example a shared query created in the portal.
data "betterado_workitemquery" "by_path" {
  project_id = data.betterado_project.example.id
  path       = "Shared Queries/Team/Open bugs"
}

# By id.
data "betterado_workitemquery" "by_id" {
  project_id = data.betterado_project.example.id
  id         = "11111111-1111-1111-1111-111111111111"
}
