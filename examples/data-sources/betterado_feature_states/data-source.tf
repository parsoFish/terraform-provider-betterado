data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_feature_states" "example" {
  feature_ids = [
    "ms.vss-work.agile",
    "ms.vss-code.version-control",
    "ms.vss-build.pipelines",
  ]

  scope_values = {
    project = data.betterado_project.example.id
  }
}

output "boards_state" {
  value = data.betterado_feature_states.example.feature_states["ms.vss-work.agile"].state
}
