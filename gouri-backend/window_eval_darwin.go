//go:build darwin

package main

import (
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

func evalWindowJS(app core.App, label, js string) error {
	if d, ok := app.(*darwin.App); ok && d != nil {
		if w, exists := d.WindowByLabel(label); exists {
			return w.Eval(js)
		}
	}
	return nil
}
