# The newest versions of the agent for every platform.
data "betterado_agent_packages" "all" {}

# The versions served for one platform.
data "betterado_agent_packages" "linux" {
  platform = "linux-x64"
}

# One exact version.
data "betterado_agent_packages" "pinned" {
  platform = "linux-x64"
  version  = "5.282.0"
}

output "agent_download_url" {
  value = data.betterado_agent_packages.linux.packages[0].download_url
}
