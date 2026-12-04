data "betterado_project" "example" {
  name = "ExampleProject"
}

# The image is base64 encoded: filebase64() reads a PNG or JPEG file.
resource "betterado_project_avatar" "example" {
  project_id = data.betterado_project.example.id
  image      = filebase64("${path.module}/avatar.png")
}
