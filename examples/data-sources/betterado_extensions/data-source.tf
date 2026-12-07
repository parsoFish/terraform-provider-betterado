data "betterado_extensions" "all" {
  include_disabled_extensions = true
}

output "installed_extension_ids" {
  value = [for e in data.betterado_extensions.all.extensions : "${e.publisher_id}.${e.extension_id}"]
}
