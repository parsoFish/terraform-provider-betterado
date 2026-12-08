resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_maven_package_version" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  group_id        = "com.example"
  artifact_id     = "my-artifact"
  package_version = "1.2.3"
}

output "maven_package_id" {
  value = data.betterado_feed_maven_package_version.example.package_id
}
