data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_security_namespace" "environment" {
  name = "Environment"
}

resource "betterado_environment" "example" {
  project_id = data.betterado_project.example.id
  name       = "staging"
}

resource "betterado_group" "reviewers" {
  scope        = data.betterado_project.example.id
  display_name = "Environment reviewers"
}

# The whole ACL of one token. It is authoritative: entries of any other principal
# are removed, and destroying the resource removes the ACL.
resource "betterado_security_acl" "example" {
  namespace_id        = data.betterado_security_namespace.environment.id
  token               = "Environments/${data.betterado_project.example.id}/${betterado_environment.example.id}"
  inherit_permissions = false

  aces = [{
    principal = betterado_group.reviewers.descriptor
    permissions = {
      View = "allow"
      Use  = "allow"
    }
  }]
}
