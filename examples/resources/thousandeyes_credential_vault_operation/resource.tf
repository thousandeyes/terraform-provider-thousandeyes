resource "thousandeyes_credential_vault_operation" "example" {
  name = "Example Credential Vault Operation"

  secrets {
    name       = "username"
    secret_key = "team/application/username"
  }

  secrets {
    name       = "password"
    secret_key = "team/application/password"
  }
}
