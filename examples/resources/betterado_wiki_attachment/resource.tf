data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_wiki" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProjectWiki"
  type       = "projectWiki"
}

# The content is the base64-encoded file; filebase64 reads a local file.
resource "betterado_wiki_attachment" "example" {
  project_id = data.betterado_project.example.id
  wiki_id    = betterado_wiki.example.id
  name       = "architecture.png"
  content    = filebase64("${path.module}/architecture.png")
}
