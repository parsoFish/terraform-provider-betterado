data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_tag_definitions" "example" {
  project_id       = data.betterado_project.example.id
  include_inactive = true
}

output "tag_names" {
  value = [for t in data.betterado_tag_definitions.example.tags : t.name]
}
