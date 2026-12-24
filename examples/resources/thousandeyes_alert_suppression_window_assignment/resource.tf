data "thousandeyes_alert_suppression_window" "maintenance" {
  name = "Monthly maintenance"
}

resource "thousandeyes_http_server" "api" {
  test_name      = "Example API endpoint"
  interval       = 120
  alerts_enabled = false
  url            = "https://api.example.com"
  agents         = ["3"]
}

resource "thousandeyes_http_server" "website" {
  test_name      = "Example website"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.example.com"
  agents         = ["3"]
}

resource "thousandeyes_alert_suppression_window_assignment" "maintenance" {
  window_id = data.thousandeyes_alert_suppression_window.maintenance.id
  test_ids = [
    thousandeyes_http_server.api.id,
    thousandeyes_http_server.website.id,
  ]
}
