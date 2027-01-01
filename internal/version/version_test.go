package version

import (
	"encoding/json"
	"os"
	"testing"
)

// The version details Windows and macOS show for the program come from
// wails.json, which cannot read AppVersion. This fails the build when the
// two differ, so a release cannot ship with a stale number there.
func TestWailsInfoMatchesAppVersion(t *testing.T) {
	data, err := os.ReadFile("../../wails.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Info struct {
			CompanyName    string `json:"companyName"`
			ProductName    string `json:"productName"`
			ProductVersion string `json:"productVersion"`
			Copyright      string `json:"copyright"`
		} `json:"info"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Info.ProductVersion != AppVersion {
		t.Errorf("wails.json info.productVersion is %q, AppVersion is %q: change both together", cfg.Info.ProductVersion, AppVersion)
	}
	if cfg.Info.CompanyName == "" || cfg.Info.ProductName == "" || cfg.Info.Copyright == "" {
		t.Errorf("wails.json info is incomplete: %+v", cfg.Info)
	}
}
