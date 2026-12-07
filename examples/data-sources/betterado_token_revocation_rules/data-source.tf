data "betterado_token_revocation_rules" "example" {}

output "revocation_rule_scopes" {
  value = [for r in data.betterado_token_revocation_rules.example.rules : r.scopes]
}
