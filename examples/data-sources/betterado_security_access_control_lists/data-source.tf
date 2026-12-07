data "betterado_project" "example" {
  name = "Fabrikam"
}

data "betterado_security_namespace" "project" {
  name = "Project"
}

data "betterado_security_namespace_token" "project" {
  namespace_name = "Project"
  identifiers = {
    project_id = data.betterado_project.example.id
  }
}

data "betterado_group" "readers" {
  project_id = data.betterado_project.example.id
  name       = "Readers"
}

# The ACL of one token, limited to the entries of one group.
data "betterado_security_access_control_lists" "readers" {
  namespace_id = data.betterado_security_namespace.project.id
  token        = data.betterado_security_namespace_token.project.token
  descriptors  = [data.betterado_group.readers.descriptor]
}

# Every ACL of a namespace below a token, without the inherited bit masks.
data "betterado_security_access_control_lists" "tree" {
  namespace_id          = data.betterado_security_namespace.project.id
  token                 = data.betterado_security_namespace_token.project.token
  recurse               = true
  include_extended_info = false
}

output "readers_allow_bits" {
  value = flatten([for acl in data.betterado_security_access_control_lists.readers.access_control_lists : [for ace in acl.aces : ace.allow]])
}
