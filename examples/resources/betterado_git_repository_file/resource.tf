data "betterado_project" "example" {
  name = "ExampleProject"
}

resource "betterado_git_repository" "example" {
  project_id = data.betterado_project.example.id
  name       = "ExampleRepo"

  initialization {
    init_type = "Clean"
  }
}

# A text file.
resource "betterado_git_repository_file" "example" {
  repository_id       = betterado_git_repository.example.id
  file                = "README.md"
  content             = "# Hello World"
  branch              = "refs/heads/main"
  commit_message      = "Initial commit"
  overwrite_on_create = true
}

# A binary file: pass the bytes as standard base64.
resource "betterado_git_repository_file" "logo" {
  repository_id  = betterado_git_repository.example.id
  file           = "assets/logo.png"
  content_base64 = var.logo_base64
  branch         = "refs/heads/main"
}

# A file created from a server-side template.
resource "betterado_git_repository_file" "gitignore" {
  repository_id = betterado_git_repository.example.id
  file          = ".gitignore"
  branch        = "refs/heads/main"

  content_template = {
    name = "Terraform.gitignore"
    type = "gitignore"
  }
}

variable "logo_base64" {
  type        = string
  description = "Base64-encoded content of the logo image."
}
