package main

import (
	laravel "go.laravel.com"

	"github.com/itbm-labs/gopress/bootstrap"
	"github.com/itbm-labs/gopress/internal/plugins"
)

func main() {
	plugins.RunSandbox()
	laravel.Run(bootstrap.Options())
}
