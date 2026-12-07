# The option a build definition's `option` block refers to by its ID.
data "betterado_build_option_definitions" "link_work" {
  name = "Automatically link new work in this build"
}

output "link_work_option_id" {
  value = data.betterado_build_option_definitions.link_work.options[0].id
}
