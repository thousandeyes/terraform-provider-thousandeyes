variable "conjur_api_key" {
  type      = string
  sensitive = true
}

resource "thousandeyes_conjur_connector" "example" {
  name    = "Example Conjur Connector"
  target  = "https://conjur.example.com"
  account = "my-conjur-account"

  authentication {
    host_id = "host/terraform"
    api_key = var.conjur_api_key
    type    = "conjur-host"
  }
}
