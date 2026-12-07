resource "betterado_group" "example" {
  display_name = "Contoso Reviewers"
}

# Read the licence rule of a group. A group without a rule is not an error:
# rule_exists is false and the other attributes are null.
data "betterado_group_licensing_rule" "example" {
  subject_descriptor = betterado_group.example.descriptor
}

output "reviewers_license" {
  value = data.betterado_group_licensing_rule.example.rule_exists ? data.betterado_group_licensing_rule.example.license : "none"
}
