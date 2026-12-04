# Disable the boards and artifacts features of a project. Only the features
# named here are managed; destroying the resource enables them again.
resource "betterado_project_features" "example" {
  project_id = "00000000-0000-0000-0000-000000000000"
  features = {
    boards    = "disabled"
    artifacts = "disabled"
  }
}
