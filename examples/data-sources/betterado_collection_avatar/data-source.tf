data "betterado_collection_avatar" "example" {}

output "avatar_sha256" {
  value = data.betterado_collection_avatar.example.sha256
}
