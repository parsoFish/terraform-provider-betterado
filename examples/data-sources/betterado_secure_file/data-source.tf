data "betterado_project" "example" {
  name = "Example Project"
}

data "betterado_secure_file" "by_name" {
  project_id = data.betterado_project.example.id
  name       = "signing-certificate.pfx"
}

# Look a secure file up by id instead of by name.
data "betterado_secure_file" "by_id" {
  project_id = data.betterado_project.example.id
  id         = data.betterado_secure_file.by_name.id
}
