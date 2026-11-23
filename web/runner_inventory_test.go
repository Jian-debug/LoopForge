package web

import (
	"os"
	"strings"
	"testing"
)

// The runners page is the place to see why a machine cannot take work:
// filters, last-seen text and the per-machine detail dialog must stay wired
// to the inventory data the API already returns.
func TestRunnerInventoryViewExposesFiltersAndDetails(t *testing.T) {
	page := readTextFile(t, "index.html")
	for _, want := range []string{
		`id="runnerFilters"`,
		`data-runner-filter=""`,
		`data-runner-filter="online"`,
		`data-runner-filter="offline"`,
		`id="runnerCount"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html is missing %s", want)
		}
	}

	app := readTextFile(t, "app/runners.js")
	for _, want := range []string{
		"function runnerVisibleList(",
		"function runnerStatusCounts(",
		"function runnerEmptyHTML(",
		"function showRunnerDetail(",
		`data-runner-detail="`,
		"需升级",
		"最后心跳",
	} {
		if !strings.Contains(app, want) {
			t.Errorf("app/runners.js is missing %s", want)
		}
	}

	css := readTextFile(t, "product-v4.css")
	for _, want := range []string{
		"#runnersView .runner-filters",
		"#runnersView .runner-filter.is-active",
		".runner-detail-panel",
		".runner-detail-grid",
		".runner-detail-runtime",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("product-v4.css is missing %s", want)
		}
	}
}

func readTextFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
