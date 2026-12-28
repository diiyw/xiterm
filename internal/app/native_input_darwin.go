package app

/*
#cgo CFLAGS: -fblocks
#cgo LDFLAGS: -framework Cocoa
#include <stdint.h>
void xiterm_layout_title_bar(uintptr_t window);
void xiterm_install_window_hooks(uintptr_t window, double tabHeight);
int xiterm_next_key_modifiers(int key);
int xiterm_take_window_moved(void);
void xiterm_remove_window_hooks(void);
*/
import "C"

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/onix-engine/onix/input"
)

func (a *App) configureNativeTitleBar() {
	C.xiterm_layout_title_bar(C.uintptr_t(a.win.NativeHandle()))
	a.windowTitleDelay = macWindowTitleDelay
}

func (a *App) setNativeWindowTitle(title string) {
	a.win.SetTitle(title)
	C.xiterm_layout_title_bar(C.uintptr_t(a.win.NativeHandle()))
}

func (a *App) installNativeInput() func() {
	C.xiterm_install_window_hooks(C.uintptr_t(a.win.NativeHandle()), C.double(tabsH))
	a.windowMoved = func() bool { return C.xiterm_take_window_moved() != 0 }
	a.keyModifiers = func(key input.KeyCode) (uv.KeyMod, bool) {
		flags := int(C.xiterm_next_key_modifiers(C.int(key)))
		if flags < 0 {
			return 0, false
		}
		var mods uv.KeyMod
		for i, mod := range []uv.KeyMod{uv.ModShift, uv.ModCtrl, uv.ModAlt, uv.ModSuper} {
			if flags&(1<<i) != 0 {
				mods |= mod
			}
		}
		return mods, true
	}
	return func() {
		a.keyModifiers = nil
		a.windowMoved = nil
		C.xiterm_remove_window_hooks()
	}
}
