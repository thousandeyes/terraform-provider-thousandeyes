package thousandeyes

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
)

const tagListPath = "/v7/tags"

func TestDataSourceThousandEyesTagRead_ByID(t *testing.T) {
	const (
		tagID = "tag-123"
		aid   = "account-group-456"
	)
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != tagListPath {
			t.Errorf("expected path %q, got %q", tagListPath, r.URL.Path)
		}
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected aid %q, got %q", aid, got)
		}
		return jsonResponse(http.StatusOK, `{"tags":[
			{"id":"other-tag","objectType":"test","key":"team","value":"network"},
			{"id":"tag-123","objectType":"dashboard","key":"team","value":"network"}
		]}`), nil
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, map[string]interface{}{
		"tag_id":      tagID,
		"object_type": "test",
		"key":         "team",
		"value":       "network",
	})
	if err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(transport, aid)); err != nil {
		t.Fatalf("expected ID lookup to succeed, got %v", err)
	}
	if d.Id() != tagID {
		t.Errorf("expected Terraform ID %q, got %q", tagID, d.Id())
	}
	if got := d.Get("tag_id").(string); got != tagID {
		t.Errorf("expected tag_id %q, got %q", tagID, got)
	}
}

func TestDataSourceThousandEyesTagRead_ByAttributesUsesFirstExactMatch(t *testing.T) {
	const (
		objectType = "test"
		key        = "team"
		value      = "network"
		firstID    = "first-match"
		aid        = "account-group-456"
	)
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected account-group scoping aid=%q, got %q", aid, got)
		}
		return jsonResponse(http.StatusOK, `{"tags":[
			{"id":"wrong-object","objectType":"dashboard","key":"team","value":"network"},
			{"id":"wrong-key","objectType":"test","key":"owner","value":"network"},
			{"id":"wrong-value","objectType":"test","key":"team","value":"platform"},
			{"id":"first-match","objectType":"test","key":"team","value":"network"},
			{"id":"second-match","objectType":"test","key":"team","value":"network"}
		]}`), nil
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, map[string]interface{}{
		"object_type": objectType,
		"key":         key,
		"value":       value,
	})
	if err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(transport, aid)); err != nil {
		t.Fatalf("expected attribute lookup to succeed, got %v", err)
	}
	if d.Id() != firstID {
		t.Errorf("expected first matching tag ID %q, got %q", firstID, d.Id())
	}
	if got := d.Get("tag_id").(string); got != firstID {
		t.Errorf("expected computed tag_id %q, got %q", firstID, got)
	}
}

func TestDataSourceThousandEyesTagRead_NotFoundByID(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.Query().Get("aid"); got != "account-group-456" {
			t.Errorf("expected account-group scoping, got aid=%q", got)
		}
		return jsonResponse(http.StatusOK, `{"tags":[{"id":"another-tag","objectType":"test","key":"team","value":"network"}]}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, map[string]interface{}{
		"tag_id": "missing-tag",
	})

	err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), `ID "missing-tag"`) {
		t.Fatalf("expected not-found error for tag ID, got %v", err)
	}
}

func TestDataSourceThousandEyesTagRead_NotFoundByAttributes(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{"tags":[{"id":"other-tag","objectType":"test","key":"team","value":"platform"}]}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, map[string]interface{}{
		"object_type": "test",
		"key":         "team",
		"value":       "network",
	})

	err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), `object_type "test", key "team", and value "network"`) {
		t.Fatalf("expected not-found error for tag attributes, got %v", err)
	}
}

func TestDataSourceThousandEyesTagRead_RejectsIncompleteSelector(t *testing.T) {
	testCases := []struct {
		name   string
		config map[string]interface{}
	}{
		{name: "no selector", config: map[string]interface{}{}},
		{name: "partial tuple", config: map[string]interface{}{"object_type": "test", "key": "team"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, tc.config)
			err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return jsonResponse(http.StatusOK, `{"tags":[]}`), nil
			}), "account-group-456"))
			if err == nil || !strings.Contains(err.Error(), "provide tag_id") {
				t.Fatalf("expected selector validation error, got %v", err)
			}
			if requests != 0 {
				t.Fatalf("expected invalid selector to fail before the API call, got %d request(s)", requests)
			}
		})
	}
}

func TestDataSourceThousandEyesTagRead_PropagatesAPIError(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusInternalServerError, `{"error":"temporary failure"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesTag().Schema, map[string]interface{}{
		"tag_id": "tag-123",
	})
	if err := dataSourceThousandEyesTagRead(d, newTagDataSourceTestClient(transport, "account-group-456")); err == nil {
		t.Fatal("expected API error to be returned")
	}
}

func TestDataSourceThousandEyesTagRegistered(t *testing.T) {
	if Provider().DataSourcesMap["thousandeyes_tag"] == nil {
		t.Fatal("thousandeyes_tag data source is not registered")
	}
}

func TestAccThousandEyesTagDataSource(t *testing.T) {
	const (
		resourceName = "thousandeyes_tag.fixture"
		byIDName     = "data.thousandeyes_tag.by_id"
		byFieldsName = "data.thousandeyes_tag.by_fields"
	)
	key := fmt.Sprintf("Terraform Provider Acceptance Tag Data Source %d", time.Now().UnixNano())
	value := "lookup"
	config := `
resource "thousandeyes_tag" "fixture" {
  key         = "` + key + `"
  value       = "` + value + `"
  object_type = "test"
  access_type = "all"
}

data "thousandeyes_tag" "by_id" {
  tag_id = thousandeyes_tag.fixture.id
}

data "thousandeyes_tag" "by_fields" {
  depends_on  = [thousandeyes_tag.fixture]
  object_type = "test"
  key         = "` + key + `"
  value       = "` + value + `"
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			return testAccCheckResourceDestroy([]ResourceType{{
				ResourceName: "thousandeyes_tag",
				GetResource: func(id string) (interface{}, error) {
					return getTag(id)
				},
			}}, s)
		},
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrPair(byIDName, "id", resourceName, "id"),
				resource.TestCheckResourceAttrPair(byIDName, "tag_id", resourceName, "id"),
				resource.TestCheckResourceAttrPair(byFieldsName, "id", resourceName, "id"),
				resource.TestCheckResourceAttrPair(byFieldsName, "tag_id", resourceName, "id"),
			),
		}},
	})
}

func newTagDataSourceTestClient(transport http.RoundTripper, aid string) *client.APIClient {
	cfg := &client.Configuration{
		ServerURL: "https://api.example.test/v7",
		HTTPClient: &http.Client{
			Transport: transport,
		},
		Context: context.WithValue(context.Background(), accountGroupIdKey, aid),
	}
	return client.NewAPIClient(cfg)
}
