# Every link type work items can be related by.
data "betterado_workitem_relation_types" "all" {}

# One link type by reference name.
data "betterado_workitem_relation_types" "child" {
  reference_name = "System.LinkTypes.Hierarchy-Forward"
}
