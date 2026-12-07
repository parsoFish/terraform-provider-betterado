# Whether Advanced Security is switched on for repositories created in the
# organisation from now on. Turning either on bills per active committer and
# needs an Azure subscription linked to the organisation.
resource "betterado_advanced_security_organization_enablement" "example" {
  enable_secret_protection_on_create = true
  enable_code_security_on_create     = false
}
