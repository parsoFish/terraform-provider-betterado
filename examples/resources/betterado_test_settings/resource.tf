# Test settings cannot be updated: changing any argument replaces them. Use public
# settings; the service refuses to delete a private one.
resource "betterado_test_settings" "example" {
  project_id  = var.project_id
  name        = "Local run"
  description = "Settings for a local test run"
  is_public   = true

  test_settings_content = <<-XML
    <TestSettings xmlns="http://microsoft.com/schemas/VisualStudio/TeamTest/2010" name="Local run" id="0c8dfb62-36ce-4137-b91a-4355cc65d353">
      <Description>Settings for a local test run</Description>
      <Execution>
        <TestTypeSpecific />
        <AgentRule name="Local" />
      </Execution>
    </TestSettings>
  XML
}

variable "project_id" {
  type        = string
  description = "Id of the project."
}
