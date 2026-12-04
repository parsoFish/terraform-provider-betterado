data "betterado_project" "example" {
  name = "MyProject"
}

# Project scope.
data "betterado_feature_flag" "example" {
  feature_id  = "ms.vss-work.agile"
  scope_name  = "project"
  scope_value = data.betterado_project.example.id
}

# Organization scope: omit scope_name and scope_value.
data "betterado_feature_flag" "organization" {
  feature_id = "ms.vss-web.additional-preview-themes-feature"
}

output "feature_state" {
  value = data.betterado_feature_flag.example.state
}
