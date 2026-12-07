data "betterado_tfvc_changeset" "example" {
  changeset_id       = 1
  include_details    = true
  include_work_items = true
  max_change_count   = 10
}

output "checked_in_by" {
  value = data.betterado_tfvc_changeset.example.checked_in_by.display_name
}
