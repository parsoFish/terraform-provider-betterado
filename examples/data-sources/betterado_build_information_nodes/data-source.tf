data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_information_nodes" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

output "summary_sections" {
  value = [for n in data.betterado_build_information_nodes.example.nodes : n.fields["SectionName"] if contains(keys(n.fields), "SectionName")]
}
