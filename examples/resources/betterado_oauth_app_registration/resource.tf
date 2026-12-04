resource "betterado_oauth_app_registration" "example" {
  registration_name        = "Example application"
  registration_description = "Reads work items on behalf of a user"
  registration_location    = "https://app.contoso.example"
  organization_name        = "Contoso"
  organization_location    = "https://www.contoso.example"
  redirect_uris            = ["https://app.contoso.example/oauth/callback"]
  scopes                   = "vso.work vso.code"
  client_type              = "confidential"
}
