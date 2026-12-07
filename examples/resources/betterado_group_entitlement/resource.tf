data "betterado_project" "example" {
  name = "MyProject"
}

# A new Azure DevOps group that carries a licence rule and is placed in a project.
resource "betterado_group_entitlement" "example" {
  display_name         = "MyTeamGroup"
  description          = "Engineers who need a Basic licence"
  account_license_type = "express"
  licensing_source     = "account"

  project_entitlements = [
    {
      project_id = data.betterado_project.example.id
      group_type = "projectContributor"
    },
  ]

  # Destroy also removes the group from every group it is a member of.
  remove_group_membership = true
}

# An existing Entra ID (AAD) group, by its object id.
resource "betterado_group_entitlement" "aad" {
  origin_id            = "00000000-0000-0000-0000-000000000000"
  origin               = "aad"
  account_license_type = "stakeholder"
}
