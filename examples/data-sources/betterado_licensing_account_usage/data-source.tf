# How many licences of each kind the organization has provisioned and uses.
data "betterado_licensing_account_usage" "example" {}

output "basic_licenses_in_use" {
  value = [
    for u in data.betterado_licensing_account_usage.example.usage : u.used_count
    if u.license_type == "express" && u.licensing_source == "account"
  ]
}
