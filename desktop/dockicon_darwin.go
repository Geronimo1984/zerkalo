package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

// Иконка в Dock задаётся напрямую: macOS иногда держит в кэше пустую заготовку
// вместо icon.icns из пакета программы.
static void zkSetDockIcon(const void *bytes, int length) {
	NSData *data = [NSData dataWithBytes:bytes length:length];
	dispatch_async(dispatch_get_main_queue(), ^{
		NSImage *image = [[NSImage alloc] initWithData:data];
		if (image != nil) {
			[NSApp setApplicationIconImage:image];
		}
	});
}
*/
import "C"

import "unsafe"

func setDockIcon(png []byte) {
	if len(png) == 0 {
		return
	}
	C.zkSetDockIcon(unsafe.Pointer(&png[0]), C.int(len(png)))
}
