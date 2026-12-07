resource "betterado_project" "example" {
  name               = "ExampleTfvcProject"
  version_control    = "Tfvc"
  work_item_template = "Agile"
}

# A text file in the TFVC repository of the project. Every change is a changeset in its history.
resource "betterado_tfvc_file" "readme" {
  project_id = betterado_project.example.id
  path       = "$/${betterado_project.example.name}/docs/readme.txt"
  content    = "Hello from Terraform"
  comment    = "Add the readme"
}
