resource "betterado_project" "example" {
  name = "Example Project"
}

resource "betterado_feed" "example" {
  name        = "my-artifacts-feed"
  project_id  = betterado_project.example.id
  description = "Packages for the example project"

  badges_enabled                = true
  hide_deleted_package_versions = true

  # Replaces the whole list of upstream sources; leave unset to keep the
  # service's default public sources.
  upstream_source = [
    {
      name     = "npmjs"
      protocol = "npm"
      location = "https://registry.npmjs.org/"
    },
  ]
}
