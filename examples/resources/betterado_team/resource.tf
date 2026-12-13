resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_team" "example" {
  project_id  = betterado_project.example.id
  name        = "Fabrikam Storefront Team"
  description = "Owns the storefront backlog"
}
