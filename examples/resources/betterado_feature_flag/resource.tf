data "betterado_project" "example" {
  name = "MyProject"
}

# Project scope: the state of a feature for one project.
resource "betterado_feature_flag" "example" {
  feature_id  = "ms.vss-work.agile"
  scope_name  = "project"
  scope_value = data.betterado_project.example.id
  state       = "enabled"

  change_reason      = "Enabled by Terraform"
  change_reason_code = "terraform"
}

# Organization scope: omit scope_name and scope_value.
resource "betterado_feature_flag" "organization" {
  feature_id = "ms.vss-web.additional-preview-themes-feature"
  state      = "enabled"
}
