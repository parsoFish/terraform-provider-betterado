# Look up an existing project to scope the subscription.
data "betterado_project" "example" {
  name = "my-project"
}

# Look up the subscriber identity.
data "betterado_identity_user" "subscriber" {
  mail = "team@example.com"
}

# Create an ADO notification subscription that sends an email
# when a work item is changed in the project.
resource "betterado_notification_subscription" "example" {
  project_id        = data.betterado_project.example.id
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = data.betterado_identity_user.subscriber.id
  channel_type      = "EmailHtml"

  # The address must belong to a member of the organization; setting it turns on
  # channel_use_custom_address.
  channel_address = "team@example.com"
  description     = "Mail the team when a bug changes"

  # Optional: override filter type (defaults to "Expression")
  filter_type = "Expression"

  # Optional: only match bugs. Key order and whitespace do not matter.
  filter_criteria = jsonencode({
    clauses = [{
      fieldName = "System.WorkItemType"
      operator  = "="
      value     = "Bug"
    }]
  })
}

# Subscribe a group and stop its members from opting out. admin_settings only
# takes effect when subscriber_id is a group or team.
resource "betterado_notification_subscription" "group" {
  project_id        = data.betterado_project.example.id
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = "00000000-0000-0000-0000-000000000000" # identity ID of a group
  channel_type      = "Group"

  admin_settings = {
    block_user_opt_out = true
  }
}

# Scope a subscription to the whole organization by leaving project_id out, and
# switch it off with an explanation. status is `enabled` or `disabled`.
resource "betterado_notification_subscription" "organization" {
  subscription_type = "ms.vss-work.workitem-changed-event"
  subscriber_id     = data.betterado_identity_user.subscriber.id
  channel_type      = "EmailHtml"

  status         = "disabled"
  status_message = "Paused while the board is reorganised"
}
