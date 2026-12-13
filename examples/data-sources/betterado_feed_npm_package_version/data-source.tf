resource "betterado_project" "example" {
  name = "Fabrikam Web"
}

resource "betterado_feed" "example" {
  name       = "fabrikam-packages"
  project_id = betterado_project.example.id
}

data "betterado_feed_npm_package_version" "example" {
  feed_id         = betterado_feed.example.id
  project_id      = betterado_project.example.id
  package_name    = "@my-scope/my-package"
  package_version = "1.2.3"
}

output "npm_deprecation" {
  value = data.betterado_feed_npm_package_version.example.deprecate_message
}
