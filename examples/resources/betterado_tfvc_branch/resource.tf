# Branches an existing branch of a project that uses TFVC version control.
# Creating and destroying the branch each check in a changeset.
resource "betterado_tfvc_branch" "release" {
  project_id  = "ExampleTfvcProject"
  path        = "$/ExampleTfvcProject/Release"
  source_path = "$/ExampleTfvcProject/Main"
  comment     = "Cut the release branch."
}
