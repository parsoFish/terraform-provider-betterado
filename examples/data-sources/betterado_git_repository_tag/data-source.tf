data "betterado_git_repository_tag" "example" {
  repository_id = "00000000-0000-0000-0000-000000000000"
  name          = "v1.0.0"
}

output "tag_commit" {
  value = data.betterado_git_repository_tag.example.peeled_object_id
}
