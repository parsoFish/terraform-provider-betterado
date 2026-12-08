resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_pypi_package_version" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  package_name    = "my-package"
  package_version = "1.2.3"
}

output "pypi_version_deleted_date" {
  value = data.betterado_feed_pypi_package_version.example.deleted_date
}
