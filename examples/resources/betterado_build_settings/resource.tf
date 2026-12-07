data "betterado_project" "example" {
  name = "MyProject"
}

# Takes over the build retention settings of the project. Destroying the resource puts back the
# values the project had before. The branch filters, artifact lists and delete flags are read-only.
resource "betterado_build_settings" "example" {
  project_id                                 = data.betterado_project.example.id
  days_to_keep_deleted_builds_before_destroy = 21

  default_retention_policy = {
    days_to_keep    = 7
    minimum_to_keep = 2
  }

  maximum_retention_policy = {
    days_to_keep    = 35
    minimum_to_keep = 12
  }
}
