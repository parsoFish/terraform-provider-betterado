data "betterado_project" "example" {
  name = "Example Project"
}

# Every secure file of the project.
data "betterado_secure_files" "all" {
  project_id = data.betterado_project.example.id
}

# The secure files a pipeline may use, narrowed to two names.
data "betterado_secure_files" "signing" {
  project_id    = data.betterado_project.example.id
  action_filter = "use"
  names         = ["signing.pfx", "provisioning.mobileprovision"]
}

output "secure_file_ids" {
  value = { for file in data.betterado_secure_files.all.secure_files : file.name => file.id }
}
