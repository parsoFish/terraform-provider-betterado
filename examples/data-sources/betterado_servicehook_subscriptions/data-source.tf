data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every subscription of the project that posts to Slack, including the ones created outside Terraform.
data "betterado_servicehook_subscriptions" "slack" {
  publisher_id       = "tfs"
  consumer_id        = "slack"
  consumer_action_id = "postMessageToChannel"

  publisher_inputs = {
    projectId = data.betterado_project.example.id
  }
}

output "slack_subscription_ids" {
  value = [for s in data.betterado_servicehook_subscriptions.slack.subscriptions : s.id]
}
