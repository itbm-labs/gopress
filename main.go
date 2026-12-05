package main

import (
	laravel "go.laravel.com"

	"github.com/itbm-labs/gopress/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
