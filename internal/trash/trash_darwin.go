package trash

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static int recycle(const char *path, char **message) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithFileSystemRepresentation:path isDirectory:NO relativeToURL:nil];
		NSURL *destination = nil;
		NSError *error = nil;
		if ([[NSFileManager defaultManager] trashItemAtURL:url resultingItemURL:&destination error:&error]) {
			if (destination.fileSystemRepresentation) *message = strdup(destination.fileSystemRepresentation);
			return 0;
		}
		if ([error.domain isEqualToString:NSCocoaErrorDomain] && error.code == NSFeatureUnsupportedError)
			return 1;
		if (error.localizedDescription.UTF8String) *message = strdup(error.localizedDescription.UTF8String);
		return -1;
	}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

func Move(path string) (string, error) {
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	var message *C.char
	status := C.recycle(name, &message)
	defer C.free(unsafe.Pointer(message))
	switch {
	case status == 1:
		return "", ErrUnsupported
	case message == nil:
		return "", errors.New("系统未确认废纸篓位置")
	case status != 0:
		return "", fmt.Errorf("移入废纸篓失败，%s", C.GoString(message))
	default:
		return C.GoString(message), nil
	}
}
