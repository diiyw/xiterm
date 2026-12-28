//go:build !darwin

package app

func (a *App) configureNativeTitleBar() {}

func (a *App) setNativeWindowTitle(title string) { a.win.SetTitle(title) }

func (a *App) installNativeInput() func() { return func() {} }
