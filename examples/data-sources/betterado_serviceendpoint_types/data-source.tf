# Every service connection type the organisation serves...
data "betterado_serviceendpoint_types" "all" {}

# ...one type, to find the scheme names and inputs to use with betterado_serviceendpoint_generic_v2...
data "betterado_serviceendpoint_types" "svn" {
  type = "subversion"
}

# ...or the types that support a scheme.
data "betterado_serviceendpoint_types" "token" {
  scheme = "Token"
}

output "subversion_schemes" {
  value = [for s in data.betterado_serviceendpoint_types.svn.types[0].authentication_schemes : s.scheme]
}

output "token_types" {
  value = [for t in data.betterado_serviceendpoint_types.token.types : t.name]
}
