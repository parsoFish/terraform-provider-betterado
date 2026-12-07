data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_wikis" "example" {
  project_id = data.betterado_project.example.id
}

output "wiki_names" {
  value = [for w in data.betterado_wikis.example.wikis : w.name]
}
