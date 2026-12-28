package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNativeWindowButtonsStayCentered(t *testing.T) {
	// Run AppKit on the main thread without starting the terminal or a GPU renderer.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	dir, err := exec.CommandContext(ctx, "go", "list", "-f", "{{.Dir}}", "github.com/onix-engine/onix/window").Output()
	if err != nil {
		t.Fatal(err)
	}
	onix := strings.TrimSpace(string(dir))
	binary := filepath.Join(t.TempDir(), "titlebar")
	build := exec.CommandContext(ctx, "xcrun", "clang", "-fblocks", "-I", onix,
		"testdata/titlebar.m", "native_input_darwin.m", filepath.Join(onix, "macos_native.m"),
		"-framework", "Cocoa", "-framework", "QuartzCore", "-framework", "CoreGraphics",
		"-framework", "UniformTypeIdentifiers", "-o", binary)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile title bar test: %v\n%s", err, out)
	}
	height := strconv.FormatFloat(windowOptions("darwin").TitleBarHeight, 'f', -1, 64)
	if out, err := exec.CommandContext(ctx, binary, height).CombinedOutput(); err != nil {
		t.Fatalf("native button alignment: %v\n%s", err, out)
	}
}
