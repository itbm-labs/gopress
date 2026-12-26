//go:build !linux

package plugins

import "errors"

const selfExe = ""

var errNoSandbox = errors.New("the plugin sandbox needs Linux")

func platformSandboxError() error { return errNoSandbox }

func enterSandbox(string, string, string, string) error { return errNoSandbox }
