//go:build linux

package main

import (
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/linux"
)

func evalWindowJS(app core.App, label, js string) error {
	if l, ok := app.(*linux.App); ok && l != nil {
		if w, exists := l.WindowByLabel(label); exists {
			return w.Eval(js)
		}
	}
	return nil
}
