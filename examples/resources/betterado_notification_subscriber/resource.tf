data "betterado_project" "example" {
  name = "my-project"
}

resource "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-team"
}

# Manage how a team is notified by default. Destroying this resource puts back
# the settings found when Terraform first managed the team.
resource "betterado_notification_subscriber" "example" {
  subscriber_id           = betterado_team.example.id
  delivery_preference     = "preferredEmailAddress"
  preferred_email_address = "my-team@example.com"
}
