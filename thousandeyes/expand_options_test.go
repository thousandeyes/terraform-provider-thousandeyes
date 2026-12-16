package thousandeyes

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/administrative"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tags"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tests"
)

func TestKnownExpandOptionsExcludeUnknown(t *testing.T) {
	assert.NotContains(t, knownExpandTestOptions(), tests.EXPANDTESTOPTIONS_UNKNOWN)
	assert.NotContains(t, knownExpandBgpTestOptions(), tests.EXPANDBGPTESTOPTIONS_UNKNOWN)
	assert.NotContains(t, knownExpandAccountGroupOptions(), administrative.EXPANDACCOUNTGROUPOPTIONS_UNKNOWN)
	assert.NotContains(t, knownExpandTagsOptions(), tags.EXPANDTAGSOPTIONS_UNKNOWN)
	assert.NotContains(t, knownExpandAlertTestOptions(), alerts.EXPANDALERTTESTOPTIONS_UNKNOWN)
	assert.Contains(t, knownExpandAlertTestOptions(), alerts.EXPANDALERTTESTOPTIONS_TEST)
}
