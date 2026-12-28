#import <Cocoa/Cocoa.h>
#include <assert.h>
#include <math.h>
#include <stdlib.h>
#include "macos_native.h"

void xiterm_layout_title_bar(uintptr_t window);
void xiterm_install_window_hooks(uintptr_t window, double tabHeight);
void xiterm_remove_window_hooks(void);

static void checkButtons(NSWindow *window, CGFloat height) {
    const NSWindowButton types[] = {NSWindowCloseButton, NSWindowMiniaturizeButton, NSWindowZoomButton};
    for (size_t i = 0; i < sizeof(types) / sizeof(types[0]); i++) {
        NSButton *button = [window standardWindowButton:types[i]];
        assert(button.window == window && !button.hidden);
        NSRect frame = [window.contentView convertRect:button.bounds fromView:button];
        assert(fabs(NSMidY(frame) - height / 2) <= 0.5);
    }
}

int main(int argc, char **argv) {
    @autoreleasepool {
        assert(argc == 2);
        CGFloat height = atof(argv[1]);
        OnixMacWindow *state = onix_macos_create(640, 400, "XiTerm", 0, 1, height, 1, 1);
        assert(state);
        NSWindow *window = (NSWindow *)onix_macos_native_window(state);
        xiterm_layout_title_bar((uintptr_t)window);
        xiterm_install_window_hooks((uintptr_t)window, height);
        checkButtons(window, height);

        [window setContentSize:NSMakeSize(800, 500)];
        onix_macos_set_title(state, "XiTerm — shell");
        xiterm_layout_title_bar((uintptr_t)window);
        [window displayIfNeeded];
        onix_macos_poll(state);
        checkButtons(window, height);

        // Simulate a late AppKit reset affecting only the last button.
        NSButton *zoom = [window standardWindowButton:NSWindowZoomButton];
        [zoom setFrameOrigin:NSMakePoint(NSMinX(zoom.frame), NSMinY(zoom.frame) + 7)];
        [[NSNotificationCenter defaultCenter] postNotificationName:NSWindowDidUpdateNotification object:window];
        checkButtons(window, height);

        xiterm_remove_window_hooks();
        onix_macos_destroy(state);
    }
}
