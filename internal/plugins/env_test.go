package plugins

import (
	"slices"
	"testing"
)

func TestPluginEnvLeavesOutSecrets(t *testing.T) {
	got := pluginEnv([]string{
		"PATH=/bin", "LC_ALL=C", "GOPRESS_PLUGIN_ENV_SHOP_KEY=1",
		"APP_KEY=secret", "DATABASE_URL=secret", "GOPRESS_THEMES_DIR=themes",
	})
	want := []string{"PATH=/bin", "LC_ALL=C", "GOPRESS_PLUGIN_ENV_SHOP_KEY=1"}
	if !slices.Equal(got, want) {
		t.Fatalf("plugin environment = %v, want %v", got, want)
	}
}
