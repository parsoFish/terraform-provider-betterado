data "betterado_project" "example" {
  name = "ExampleProject"
}

data "betterado_wiki_page" "by_path" {
  project_id      = data.betterado_project.example.id
  wiki_id         = "00000000-0000-0000-0000-000000000001"
  path            = "/MyPage"
  recursion_level = "full"
}

data "betterado_wiki_page" "by_id" {
  project_id = data.betterado_project.example.id
  wiki_id    = "00000000-0000-0000-0000-000000000001"
  id         = "12"
}

output "sub_page_paths" {
  value = [for p in data.betterado_wiki_page.by_path.sub_pages : p.path]
}
