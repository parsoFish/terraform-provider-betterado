resource "betterado_project" "example" {
  name = "Example Project"
}

# Authenticate with a token...
resource "betterado_serviceendpoint_cargo" "token" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Cargo Token"
  url                   = "https://crates.io"
  token                 = "crates-io-token"
}

# ...or with a user name and password.
resource "betterado_serviceendpoint_cargo" "basic" {
  project_id            = betterado_project.example.id
  service_endpoint_name = "Example Cargo Basic"
  url                   = "sparse+https://pkgs.dev.azure.com/example/_packaging/example/Cargo/index/"
  username              = "user"
  password              = "personal-access-token"
}
