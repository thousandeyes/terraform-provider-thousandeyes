package thousandeyes

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/dashboards"
)

func TestBuildColorGridWidget(t *testing.T) {
	widget := buildColorGridWidget(map[string]interface{}{
		"type":        "Color Grid",
		"title":       "Color Grid",
		"visual_mode": "Full",
		"data_source": "ALERTS",
		"color_grid_config": []interface{}{
			map[string]interface{}{
				"min_scale":            float64(0),
				"max_scale":            float64(100),
				"unit":                 "Mbps",
				"cards":                "COUNTRY",
				"group_cards_by":       "TEST",
				"columns":              2,
				"limit":                6,
				"sort_by":              "VaLuE",
				"sort_direction":       "DESCENDING",
				"sort_group_by":        "Alphabetical",
				"sort_group_direction": "AsCeNdInG",
			},
		},
	})

	w := widget.ApiColorGridWidget
	assert.NotNil(t, w)
	assert.Equal(t, "Color Grid", w.GetType())
	assert.Equal(t, dashboards.ColorGridDatasource("ALERTS"), w.GetDataSource())
	assert.Equal(t, float32(0), w.GetMinScale())
	assert.Equal(t, float32(100), w.GetMaxScale())
	assert.Equal(t, dashboards.ApiWidgetFixedYScalePrefix("Mbps"), w.GetUnit())
	assert.Equal(t, dashboards.ApiAggregateProperty("COUNTRY"), w.GetCards())
	assert.Equal(t, dashboards.ApiAggregateProperty("TEST"), w.GetGroupCardsBy())
	assert.Equal(t, int32(2), w.GetColumns())
	assert.Equal(t, int32(6), w.GetLimit())
	assert.Equal(t, dashboards.LEGACYWIDGETSORTPROPERTY_VALUE, w.GetSortBy())
	assert.Equal(t, dashboards.LEGACYWIDGETSORTDIRECTION_DESCENDING, w.GetSortDirection())
	assert.Equal(t, dashboards.LEGACYWIDGETSORTPROPERTY_ALPHABETICAL, w.GetSortGroupBy())
	assert.Equal(t, dashboards.LEGACYWIDGETSORTDIRECTION_ASCENDING, w.GetSortGroupDirection())
}

func TestMapColorGridWidget(t *testing.T) {
	w := dashboards.NewApiColorGridWidget("Color Grid")
	w.SetId("widget-123")
	w.SetTitle("Color Grid")
	w.SetVisualMode(dashboards.VisualMode("Full"))
	w.SetDataSource(dashboards.ColorGridDatasource("ALERTS"))
	w.SetMinScale(0)
	w.SetMaxScale(100)
	w.SetUnit(dashboards.ApiWidgetFixedYScalePrefix("Mbps"))
	w.SetCards(dashboards.ApiAggregateProperty("COUNTRY"))
	w.SetGroupCardsBy(dashboards.ApiAggregateProperty("TEST"))
	w.SetColumns(2)
	w.SetLimit(6)
	w.SetSortBy(dashboards.LegacyWidgetSortProperty("Value"))
	w.SetSortDirection(dashboards.LegacyWidgetSortDirection("Descending"))
	w.SetSortGroupBy(dashboards.LegacyWidgetSortProperty("Alphabetical"))
	w.SetSortGroupDirection(dashboards.LegacyWidgetSortDirection("Ascending"))

	data, err := mapColorGridWidget(dashboards.ApiColorGridWidgetAsApiWidget(w))
	assert.NoError(t, err)
	assert.Equal(t, "Color Grid", data["type"])
	assert.Equal(t, "ALERTS", data["data_source"])

	config := data["color_grid_config"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, float64(0), config["min_scale"])
	assert.Equal(t, float64(100), config["max_scale"])
	assert.Equal(t, "Mbps", config["unit"])
	assert.Equal(t, "COUNTRY", config["cards"])
	assert.Equal(t, "TEST", config["group_cards_by"])
	assert.Equal(t, 2, config["columns"])
	assert.Equal(t, 6, config["limit"])
	assert.Equal(t, "value", config["sort_by"])
	assert.Equal(t, "descending", config["sort_direction"])
	assert.Equal(t, "alphabetical", config["sort_group_by"])
	assert.Equal(t, "ascending", config["sort_group_direction"])
}

func TestMapColorGridWidgetIncludesDefaultColumns(t *testing.T) {
	w := dashboards.NewApiColorGridWidget("Color Grid")
	w.SetColumns(1)

	data, err := mapColorGridWidget(dashboards.ApiColorGridWidgetAsApiWidget(w))
	assert.NoError(t, err)

	config := data["color_grid_config"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, 1, config["columns"])
}

func TestColorGridOrderingStablePlanAfterRefresh(t *testing.T) {
	api := dashboards.NewApiDashboard()
	api.SetTitle("Color Grid ordering")
	widget := dashboards.NewApiColorGridWidget("Color Grid")
	widget.SetSortBy(dashboards.LEGACYWIDGETSORTPROPERTY_VALUE)
	widget.SetSortDirection(dashboards.LEGACYWIDGETSORTDIRECTION_DESCENDING)
	widget.SetSortGroupBy(dashboards.LEGACYWIDGETSORTPROPERTY_ALPHABETICAL)
	widget.SetSortGroupDirection(dashboards.LEGACYWIDGETSORTDIRECTION_ASCENDING)
	api.SetWidgets([]dashboards.ApiWidget{dashboards.ApiColorGridWidgetAsApiWidget(widget)})

	state := dashboardResourceDataAfterRead(t, api).State()
	require.Equal(t, "value", state.Attributes["widgets.0.color_grid_config.0.sort_by"])
	require.Equal(t, "descending", state.Attributes["widgets.0.color_grid_config.0.sort_direction"])

	for _, tc := range []struct {
		name                string
		config              map[string]interface{}
		wantDirectionChange bool
	}{
		{name: "omitted fields use API defaults", config: map[string]interface{}{}},
		{name: "unchanged configuration", config: map[string]interface{}{"sort_by": "value", "sort_direction": "descending"}},
		{
			name: "case-only differences",
			config: map[string]interface{}{
				"sort_by":              "Value",
				"sort_direction":       "DESCENDING",
				"sort_group_by":        "aLpHaBeTiCaL",
				"sort_group_direction": "Ascending",
			},
		},
		{name: "changed direction", config: map[string]interface{}{"sort_by": "value", "sort_direction": "ascending"}, wantDirectionChange: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"title": api.GetTitle(),
				"widgets": []interface{}{map[string]interface{}{
					"type":              "Color Grid",
					"color_grid_config": []interface{}{tc.config},
				}},
			})
			diff := dashboardDiff(t, state, cfg)
			if tc.wantDirectionChange {
				require.NotNil(t, diff)
				require.Contains(t, diff.Attributes, "widgets.0.color_grid_config.0.sort_direction")
				require.Equal(t, "ascending", diff.Attributes["widgets.0.color_grid_config.0.sort_direction"].New)
			} else if diff != nil {
				require.NotContains(t, diff.Attributes, "widgets.0.color_grid_config.0.sort_by")
				require.NotContains(t, diff.Attributes, "widgets.0.color_grid_config.0.sort_direction")
				require.NotContains(t, diff.Attributes, "widgets.0.color_grid_config.0.sort_group_by")
				require.NotContains(t, diff.Attributes, "widgets.0.color_grid_config.0.sort_group_direction")
			}
		})
	}
}
