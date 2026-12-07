data "betterado_project" "example" {
  name = "ExampleProject"
}

# Look a wiki up by name...
data "betterado_wiki" "by_name" {
  project_id = data.betterado_project.example.id
  name       = "MyCodeWiki"
}

# ...or by its ID.
data "betterado_wiki" "by_id" {
  project_id = data.betterado_project.example.id
  id         = "00000000-0000-0000-0000-000000000000"
}

output "wiki_remote_url" {
  value = data.betterado_wiki.by_name.remote_url
}
