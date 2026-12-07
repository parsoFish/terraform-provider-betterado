data "betterado_project" "example" {
  name = "Contoso Web"
}

resource "betterado_user_entitlement" "example" {
  principal_name       = "user@example.com"
  account_license_type = "express"
  licensing_source     = "account"

  # Optional: place the user in a project group and a team.
  project_entitlements = [{
    project_id = data.betterado_project.example.id
    group_type = "projectContributor"
  }]
}
