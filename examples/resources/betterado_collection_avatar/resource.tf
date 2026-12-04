resource "betterado_collection_avatar" "example" {
  value = filebase64("${path.module}/organization.png")
}
