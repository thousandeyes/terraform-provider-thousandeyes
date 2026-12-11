package thousandeyes

import (
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestScheduledEndpointLookupSDKV4Variants(t *testing.T) {
	for _, kind := range []string{"agent-to-server", "http-server"} {
		t.Run(kind, func(t *testing.T) {
			client := newEndpointAgentTestClient(endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return endpointAgentJSONResponse(http.StatusOK, `{"tests":[{"type":"`+kind+`","testId":"test-123","testName":"target"}]}`), nil
			}), "")
			d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointScheduledTest().Schema, map[string]interface{}{"test_name": "target"})
			if err := dataSourceThousandeyesEndpointScheduledTestRead(d, client); err != nil {
				t.Fatal(err)
			}
			if d.Id() != "test-123" {
				t.Fatalf("got ID %q", d.Id())
			}
		})
	}
}
