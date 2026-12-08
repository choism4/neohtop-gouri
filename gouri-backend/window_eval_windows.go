//go:build windows

package main

import (
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/windows"
)

func evalWindowJS(app core.App, label, js string) error {
	if wApp, ok := app.(*windows.App); ok && wApp != nil {
		if w, exists := wApp.WindowByLabel(label); exists {
			return w.Eval(js)
		}
	}
	return nil
}
