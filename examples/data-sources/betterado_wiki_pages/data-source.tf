data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_wikis" "example" {
  project_id = data.betterado_project.example.id
}

data "betterado_wiki_pages" "example" {
  project_id = data.betterado_project.example.id
  wiki_id    = data.betterado_wikis.example.wikis[0].id
  version    = data.betterado_wikis.example.wikis[0].version
}

output "page_paths" {
  value = [for p in data.betterado_wiki_pages.example.pages : p.path]
}
