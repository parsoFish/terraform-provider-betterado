# Every icon a work item type can use.
data "betterado_workitem_icons" "all" {}

# One icon by name.
data "betterado_workitem_icons" "clipboard" {
  name = "icon_clipboard"
}
