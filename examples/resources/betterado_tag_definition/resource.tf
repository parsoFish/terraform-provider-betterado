resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_tag_definition" "example" {
  project_id = betterado_project.example.id
  name       = "release-candidate"
}

# A definition kept but no longer offered.
resource "betterado_tag_definition" "retired" {
  project_id = betterado_project.example.id
  name       = "legacy"
  active     = false
}
