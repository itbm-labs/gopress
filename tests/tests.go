package tests

import (
	"path/filepath"
	"runtime"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/itbm-labs/gopress/bootstrap"
)

func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
}

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	root := repoRoot()
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":                           "testing",
			"APP_DEBUG":                         "true",
			"APP_URL":                           "http://localhost",
			"DATABASE_URL":                      "sqlite:" + filepath.Join(root, "storage", "test.sqlite"),
			"GOPRESS_THEMES_DIR":                filepath.Join(root, "themes"),
			"GOPRESS_PLUGINS_DIR":               filepath.Join(root, "plugins"),
			"BCRYPT_ROUNDS":                     "4",
			"GOPRESS_OUTBOUND_ALLOWED_NETWORKS": "127.0.0.1,::1",
			"BROADCAST_CONNECTION":              "discard",
			"CACHE_STORE":                       "memory",
			"FEATURE_STORE":                     "memory",
			"INERTIA_SSR":                       "false",
			"MAIL_MAILER":                       "log",
			"OTEL_SDK_DISABLED":                 "true",
			"QUEUE_CONNECTION":                  "sync",
			"SEARCH_ENGINE":                     "database",
			"SESSION_DRIVER":                    "memory",
			"SMS_SENDER":                        "log",
			"WORKFLOW_STORE":                    "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
