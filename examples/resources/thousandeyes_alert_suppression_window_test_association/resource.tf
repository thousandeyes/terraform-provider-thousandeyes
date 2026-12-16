data "thousandeyes_alert_suppression_window" "maintenance" {
  name = "Monthly maintenance"
}

resource "thousandeyes_http_server" "example" {
  test_name      = "Example HTTP test"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = ["3"]
}

resource "thousandeyes_alert_suppression_window_test_association" "example" {
  window_id = data.thousandeyes_alert_suppression_window.maintenance.id
  test_id   = thousandeyes_http_server.example.id
}
