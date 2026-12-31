//go:build production

package csp

import "testing"

func TestProductionBuildInstallsCSP(t *testing.T) {
	if assetMiddleware == nil {
		t.Fatal("production build has no CSP middleware")
	}
}
