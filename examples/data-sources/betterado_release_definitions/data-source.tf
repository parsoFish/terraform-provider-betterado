data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_release_definitions" "all" {
  project_id = data.betterado_project.example.id
}

data "betterado_release_definitions" "in_folder" {
  project_id = data.betterado_project.example.id
  path       = "\\MyFolder"
}

# Only definitions whose name matches exactly, newest id first, with their stages and variables.
data "betterado_release_definitions" "one" {
  project_id          = data.betterado_project.example.id
  name                = "Deploy web"
  is_exact_name_match = true
  query_order         = "idDescending"
  expand              = ["environments", "variables"]
}

# One page of ten at a time; pass next_continuation_token as continuation_token for the next page.
data "betterado_release_definitions" "page" {
  project_id = data.betterado_project.example.id
  top        = 10
}

output "next_page_token" {
  value = data.betterado_release_definitions.page.next_continuation_token
}

output "stage_names" {
  value = [for e in data.betterado_release_definitions.one.release_definitions[0].environments : e.name]
}

output "definition_names" {
  value = [for d in data.betterado_release_definitions.all.release_definitions : d.name]
}
