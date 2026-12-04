data "betterado_workitem_artifact_link_types" "example" {}

output "artifact_link_types" {
  value = data.betterado_workitem_artifact_link_types.example.link_types[*].link_type
}
