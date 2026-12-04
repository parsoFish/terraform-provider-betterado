# A feature definition served by the organization host.
data "betterado_feature" "boards" {
  feature_id = "ms.vss-work.agile"
}

# A definition that only another service host of the organization serves.
data "betterado_feature" "combined_form" {
  feature_id   = "ms.vss-aex-acquisition.core-combined-form-feature"
  service_host = "vsaex"
}

output "boards_default_state" {
  value = data.betterado_feature.boards.default_state
}

output "boards_scopes" {
  value = data.betterado_feature.boards.scopes
}

output "combined_form_rule_properties" {
  value = { for r in data.betterado_feature.combined_form.default_value_rules : r.name => { for k, v in r.properties : k => jsondecode(v) } }
}
