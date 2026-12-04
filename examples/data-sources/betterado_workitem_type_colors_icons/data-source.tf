data "betterado_workitem_type_colors_icons" "example" {
  project_name = "my-project" # the service answers by project name
}

output "bug_icon" {
  value = one([for type in data.betterado_workitem_type_colors_icons.example.colors_and_icons : type.icon if type.work_item_type_name == "Bug"])
}
