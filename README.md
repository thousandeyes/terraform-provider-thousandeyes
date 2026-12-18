# Terraform Provider for ThousandEyes [![GitHub tag (latest SemVer)](https://img.shields.io/github/v/tag/thousandeyes/terraform-provider-thousandeyes?label=release)](https://github.com/thousandeyes/terraform-provider-thousandeyes/releases) [![license](https://img.shields.io/github/license/thousandeyes/terraform-provider-thousandeyes.svg)]()

The Terraform provider for ThousandEyes allows you to manage resources in [ThousandEyes](https://www.thousandeyes.com/).

This provider version is only compatible with the [ThousandEyes API v7](https://developer.cisco.com/docs/thousandeyes/introduction/).

The same breaking changes are applied to the provider as they are to the API.

## Requirements

- [Terraform](https://www.terraform.io/downloads.html) 0.12.x
- [Go](https://golang.org/doc/install) 1.25 (to build the provider plugin)

## Usage
The provider is on the Terraform registry. To use it, add the following code and run `terraform init`:

```hcl
terraform {
  required_providers {
    thousandeyes = {
      source = "thousandeyes/thousandeyes"
      version = ">= 3.0.0"
    }
  }
}
```

### Setting up provider
```hcl
provider "thousandeyes" {
  token = "xxxxxx-xxxx-xxxx-xxxx-xxxxxxxxx"
}

```

The provider requires a token. The token can be set on the `token` variable, as shown in the example, or it may instead be passed via the `TE_TOKEN` environment variable.

The provider also supports the following optional settings:

- `account_group_id` may be set to distinguish between affected account groups, if your ThousandEyes account supports more than one.  This may instead be set by the environment variable `TE_AID`.
- `timeout` may be set to specify the number of seconds to wait for responses from the ThousandEyes endpoints.  This may instead be set by the environment variable `TE_TIMEOUT`.  If this is unset or set to `0`, then the thousandeyes-sdk-go library will use its default settings.
- `api_sdk_logs_enabled` can be enabled to assist with troubleshooting by providing detailed logs from the ThousandEyes SDK. The default value is `false`.


### Examples
Example of an HTTP test:

```hcl
data "thousandeyes_agent" "arg_cordoba" {
  agent_name = "Cordoba, Argentina"
}

resource "thousandeyes_http_server" "example_http_server_test" {
  test_name      = "Example HTTP test set from Terraform provider"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = [data.thousandeyes_agent.arg_cordoba.id]
}
```

Example of looking up a configured Network and App Synthetic test:

```hcl
data "thousandeyes_test" "api" {
  test_name = "Production API availability"
}

output "test_id" {
  value = data.thousandeyes_test.api.test_id
}
```

Set `test_name` to the exact name of the configured test. Saved events are excluded. A missing test returns an error; if multiple tests match, the first match is returned. The matching test ID is available as `test_id`.
When `account_group_id` (or `TE_AID`) is configured, the lookup is scoped to that account group.

### Supported tests
- [X] agent-to-agent
- [X] agent-to-server
- [X] bgp
- [X] dnssec
- [X] dns-server
- [X] dns-trace
- [X] ftp-server
- [X] http-server
- [X] page-load
- [X] sip-server
- [X] voice (RTP stream)
- [X] web-transactions
- [X] api

### Supported additional resources
- [X] alert rules
- [X] connectors
- [X] connector assignments
- [X] tags
- [X] tag assignments
- [X] account groups
- [X] account group quotas
- [X] users
- [X] roles
- [X] dashboards

## Building The Provider
Clone repository to: `$GOPATH/src/github.com/thousandeyes/terraform-provider-thousandeyes`

```sh
$ git clone git@github.com:thousandeyes/terraform-provider-thousandeyes $GOPATH/src/github.com/thousandeyes/terraform-provider-thousandeyes
```

Enter the provider directory and build the provider:

```sh
$ cd $GOPATH/src/github.com/thousandeyes/terraform-provider-thousandeyes
$ make build
```

Follow the instructions to [install it as a plugin](https://developer.hashicorp.com/terraform/plugin#installing-a-plugin). After placing it into your plugins directory,  run `terraform init` to initialize it.

### Quota acceptance tests

Quota tests run in the existing acceptance job on same-repository pull requests. To run them locally, set `TF_ACC=1`, `TE_API_ENDPOINT=https://api.stg.thousandeyes.com/v7`, and the following environment variables:

- `TE_TOKEN` (CI secret): can list account groups, read usage, and edit organization and account group quotas.
- `TE_READONLY_TOKEN` (CI secret): can look up the same account group, but lacks `Edit organization and account group quotas`; `GET /quotas` must return HTTP 403.
- `TE_ACCOUNT_GROUP_NAME`: name of the existing group to look up (`API Team TF Providers` in CI).
- `TE_QUOTA_BASE_VALUE`: minimum starting quota for the test. The tests raise it as needed for existing quota or usage and use distinct values for update and drift.

Run `go test -v -count=1 -run '^TestAccThousandEyesAccountGroupQuota' ./thousandeyes`.

The group's organization must have a provisioned quota with capacity for the test values and at least one existing quota assignment on another account group. The tests temporarily modify the target assignment and restore its original value (or absence) during cleanup. Avoid concurrent runs against this fixture. Missing credentials or fixtures fail the suite.

## Maintainers
This provider plugin is maintained by the ThousandEyes engineering team and accepts community contributions.

> [!NOTE]  
> The `docs/` folder should not be changed manually. Instead, if there are changes to the examples, inputs/outputs of any `data_source` or `resource`, you need to run `go generate` locally and commit the resulting changes to the `.md` files. 


## Support

Join the discussion in the [ThousandEyes Community](https://community.cisco.com/t5/thousandeyes/bd-p/disc-thousandeyes).
For bug reports, feature requests, or questions about this provider, please contact [ThousandEyes Support](https://docs.thousandeyes.com/product-documentation/getting-started/getting-support-from-thousandeyes#contacting-support).

## Acknowledgements
ThousandEyes would like to thank William Fleming, John Dyer, and Joshua Blanchard for their contribution and community maintenance of this project.


## Changelog

See https://github.com/thousandeyes/terraform-provider-thousandeyes/releases.
