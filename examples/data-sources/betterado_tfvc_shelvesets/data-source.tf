# The shelvesets of the organisation that belong to one owner, with the changes of each.
data "betterado_tfvc_shelvesets" "example" {
  owner                 = "Jamal Hartnett"
  changes_per_shelveset = 20
}

output "shelveset_names" {
  value = [for shelveset in data.betterado_tfvc_shelvesets.example.shelvesets : shelveset.name]
}
