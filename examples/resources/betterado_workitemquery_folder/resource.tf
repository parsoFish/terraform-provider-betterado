data "betterado_project" "example" {
  name = "my-project"
}

resource "betterado_workitemquery_folder" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-folder"
  area       = "My Queries"
}

# A nested folder. Changing its name or parent moves it in place.
resource "betterado_workitemquery_folder" "nested" {
  project_id = data.betterado_project.example.id
  name       = "my-nested-folder"
  parent_id  = betterado_workitemquery_folder.example.id
}
