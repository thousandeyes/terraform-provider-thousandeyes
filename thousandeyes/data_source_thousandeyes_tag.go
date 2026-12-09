package thousandeyes

import (
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/tags"
)

func dataSourceThousandEyesTag() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandEyesTagRead,
		Schema: map[string]*schema.Schema{
			"tag_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				Description:  "Tag ID to look up. When set, this takes precedence over object_type, key, and value. The matching ID is also returned when looking up by attributes.",
			},
			"object_type": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				Description:  "Exact object type to match when looking up by attributes. Required with key and value when tag_id is not set.",
			},
			"key": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				Description:  "Exact tag key to match when looking up by attributes. Required with object_type and value when tag_id is not set.",
			},
			"value": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				Description:  "Exact tag value to match when looking up by attributes. Required with object_type and key when tag_id is not set.",
			},
		},
		Description: "Looks up an existing tag in the configured account group by tag ID or by the exact object_type, key, and value tuple. No match returns an error; if multiple tags match, the first API result is returned.",
	}
}

func dataSourceThousandEyesTagRead(d *schema.ResourceData, meta interface{}) error {
	tagID := d.Get("tag_id").(string)
	objectType := d.Get("object_type").(string)
	key := d.Get("key").(string)
	value := d.Get("value").(string)

	lookupByID := tagID != ""
	if !lookupByID && (objectType == "" || key == "" || value == "") {
		return fmt.Errorf("provide tag_id, or provide all of object_type, key, and value")
	}

	apiClient := meta.(*client.APIClient)
	api := (*tags.TagsAPIService)(&apiClient.Common)

	log.Printf("[INFO] Looking up ThousandEyes tag")
	req := api.GetTags()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("received an empty response while looking up a ThousandEyes tag")
	}

	var found *tags.Tag
	for i := range resp.GetTags() {
		tag := &resp.GetTags()[i]
		if lookupByID {
			if tag.GetId() == tagID {
				found = tag
				break
			}
			continue
		}
		if string(tag.GetObjectType()) == objectType && tag.GetKey() == key && tag.GetValue() == value {
			found = tag
			break
		}
	}
	if found == nil {
		if lookupByID {
			return fmt.Errorf("unable to locate a tag with ID %q", tagID)
		}
		return fmt.Errorf("unable to locate a tag with object_type %q, key %q, and value %q", objectType, key, value)
	}
	if found.GetId() == "" {
		return fmt.Errorf("matched tag was returned without an ID")
	}

	d.SetId(found.GetId())
	if err := d.Set("tag_id", found.GetId()); err != nil {
		return err
	}
	return nil
}
