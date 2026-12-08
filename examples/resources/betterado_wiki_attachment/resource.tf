data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_wiki" "example" {
  project_id = data.betterado_project.example.id
  name       = "MyProjectWiki"
  type       = "projectWiki"
}

# The content is a base64-encoded file; filebase64() produces one from a local file.
resource "betterado_wiki_attachment" "example" {
  project_id = data.betterado_project.example.id
  wiki_id    = betterado_wiki.example.id
  name       = "architecture.png"
  content    = var.architecture_diagram_base64
}

variable "architecture_diagram_base64" {
  type        = string
  description = "Base64-encoded content of the diagram image."
}
