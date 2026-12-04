# Every proxy registration of the organisation.
data "betterado_proxies" "all" {}

# The registration under one URL.
data "betterado_proxies" "one" {
  proxy_url = "https://proxy.example.com/"
}

output "proxy_sites" {
  value = [for p in data.betterado_proxies.all.proxies : p.site]
}
