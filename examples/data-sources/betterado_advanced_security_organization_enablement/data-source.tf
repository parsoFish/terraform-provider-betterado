data "betterado_advanced_security_organization_enablement" "example" {}

output "repositories_with_secret_protection" {
  value = [
    for r in data.betterado_advanced_security_organization_enablement.example.repositories : r.repository_id
    if r.secret_protection_enabled == true
  ]
}
