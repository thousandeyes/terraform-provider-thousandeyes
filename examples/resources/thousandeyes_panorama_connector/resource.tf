variable "panorama_token" {
  type      = string
  sensitive = true
}

resource "thousandeyes_panorama_connector" "example" {
  name   = "Example Panorama Connector"
  target = "https://panorama.example.com"

  authentication {
    type  = "other-token"
    token = var.panorama_token
  }
}
