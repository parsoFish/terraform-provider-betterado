# Look up a built-in field by reference name.
data "betterado_workitemtracking_field" "title" {
  reference_name = "System.Title"
}

# Look up a field as the project sees it.
data "betterado_workitemtracking_field" "state" {
  reference_name = "System.State"
  project_id     = "00000000-0000-0000-0000-000000000000"
}

output "title_type" {
  value = data.betterado_workitemtracking_field.title.type
}
