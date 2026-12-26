package commands

import (
	laravel "go.laravel.com"
)

// All registers all compiled GoPress WP-CLI-equivalent console commands.
var All = []laravel.Command{
	&PluginList{},
	&PluginInstall{},
	&PluginActivate{},
	&PluginDeactivate{},
	&ThemeList{},
	&ThemeActivate{},
	&UserCreate{},
	&UserPassword{},
	&SiteList{},
	&SiteCreate{},
	&ImportWXR{},
	&ExportWXR{},
	&SearchReplace{},
	&CacheFlush{},
	&HealthCheck{},
}
