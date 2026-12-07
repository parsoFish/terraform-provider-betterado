data "betterado_project" "example" {
  name = "ExampleTfvcProject"
}

# One file with its text.
data "betterado_tfvc_item" "readme" {
  project_id      = data.betterado_project.example.id
  path            = "$/ExampleTfvcProject/docs/readme.txt"
  include_content = true
}

# A folder and the items directly below it.
data "betterado_tfvc_item" "docs" {
  project_id      = data.betterado_project.example.id
  path            = "$/ExampleTfvcProject/docs"
  recursion_level = "one_level"
}

output "readme_text" {
  value = data.betterado_tfvc_item.readme.content
}
