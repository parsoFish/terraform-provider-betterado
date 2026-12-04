# Incoming WebHook service connection.
resource "betterado_serviceendpoint_incomingwebhook" "example" {
  project_id            = var.project_id
  service_endpoint_name = "my-incoming-webhook"
  webhook_name          = "my-webhook"
  secret                = var.webhook_secret
  http_header           = "X-Hub-Signature"
  description           = "Incoming WebHook connection"
}

variable "project_id" {
  type = string
}

variable "webhook_secret" {
  type      = string
  sensitive = true
}
