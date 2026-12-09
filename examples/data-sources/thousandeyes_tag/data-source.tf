data "thousandeyes_tag" "existing" {
  object_type = "test"
  key         = "team"
  value       = "network"
}

resource "thousandeyes_tag_assignment" "existing_tag" {
  tag_id = data.thousandeyes_tag.existing.id

  assignments {
    id   = "123456"
    type = "test"
  }
}

data "thousandeyes_tag" "by_id" {
  tag_id = "123456"
}
