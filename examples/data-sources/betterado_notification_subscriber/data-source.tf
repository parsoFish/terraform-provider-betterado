data "betterado_project" "example" {
  name = "my-project"
}

data "betterado_team" "example" {
  project_id = data.betterado_project.example.id
  name       = "my-team"
}

data "betterado_notification_subscriber" "example" {
  subscriber_id = data.betterado_team.example.id
}

output "delivery_preference" {
  value = data.betterado_notification_subscriber.example.delivery_preference
}
