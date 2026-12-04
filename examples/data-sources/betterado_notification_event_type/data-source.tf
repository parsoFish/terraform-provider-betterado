data "betterado_notification_event_type" "work_item" {
  event_type = "ms.vss-work.workitem-changed-event"
}

output "work_item_event_roles" {
  value = [for role in data.betterado_notification_event_type.work_item.roles : role.id]
}
