variable "quota_account_group_name" {
  type = string
}

data "thousandeyes_account_group" "primary" {
  name = var.quota_account_group_name
}

resource "thousandeyes_account_group_quota" "primary" {
  organization_id  = data.thousandeyes_account_group.primary.org_id
  account_group_id = data.thousandeyes_account_group.primary.aid
  value            = local.quota_value
}
