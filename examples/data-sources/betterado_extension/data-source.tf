# Read an extension that is installed in the organization, built-in extensions included.
data "betterado_extension" "feed" {
  publisher_id = "ms"
  extension_id = "feed"
}

output "feed_version" {
  value = data.betterado_extension.feed.version
}
