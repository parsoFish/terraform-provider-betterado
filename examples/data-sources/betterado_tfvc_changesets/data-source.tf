data "betterado_project" "example" {
  name = "ExampleTfvcProject"
}

# The ten latest changesets that touched one folder.
data "betterado_tfvc_changesets" "example" {
  project_id  = data.betterado_project.example.id
  item_path   = "$/ExampleTfvcProject/src"
  max_results = 10
}

output "latest_author" {
  value = data.betterado_tfvc_changesets.example.changesets[0].author.display_name
}
