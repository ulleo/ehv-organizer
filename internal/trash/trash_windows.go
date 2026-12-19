package trash

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createOperation  = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	createItem       = windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")
	fileOperation, _ = windows.GUIDFromString("{3AD05575-8857-4850-9277-11B85BDB8E09}")
	iidOperation, _  = windows.GUIDFromString("{947AAB5F-0A5C-4C13-B4D6-4BF7836FC9F8}")
	iidItem, _       = windows.GUIDFromString("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")
	iidSink, _       = windows.GUIDFromString("{04B0F1A7-9490-44BC-96E1-4296A31252E2}")
	iidUnknown, _    = windows.GUIDFromString("{00000000-0000-0000-C000-000000000046}")
)

// IFileOperation and IShellItem, in shobjidl_core.h vtable order.
type operation struct {
	vt *struct {
		QueryInterface, AddRef, Release, Advise, Unadvise, SetOperationFlags   uintptr
		SetProgressMessage, SetProgressDialog, SetProperties, SetOwnerWindow   uintptr
		ApplyPropertiesToItem, ApplyPropertiesToItems, RenameItem, RenameItems uintptr
		MoveItem, MoveItems, CopyItem, CopyItems, DeleteItem, DeleteItems      uintptr
		NewItem, PerformOperations, GetAnyOperationsAborted                    uintptr
	}
}
type shellItem struct {
	vt *struct{ QueryInterface, AddRef, Release, BindToHandler, GetParent, GetDisplayName uintptr }
}

func Move(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE means this thread was already initialized in the same mode.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(1) {
		return "", err
	}
	defer windows.CoUninitialize()

	var item *shellItem
	hr, _, _ := createItem.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&iidItem)), uintptr(unsafe.Pointer(&item)))
	if int32(hr) < 0 {
		return "", shellError(hr)
	}
	if item == nil {
		return "", errors.New("Windows 未返回目标文件")
	}
	defer syscall.SyscallN(item.vt.Release, uintptr(unsafe.Pointer(item)))

	sink := &progressSink{vt: &progressMethods}
	sink.refs.Store(1)
	// COM retains the callback until the operation is released.
	var pin runtime.Pinner
	pin.Pin(sink)
	defer pin.Unpin()
	var op *operation
	const inprocServer = 1
	hr, _, _ = createOperation.Call(uintptr(unsafe.Pointer(&fileOperation)), 0, inprocServer, uintptr(unsafe.Pointer(&iidOperation)), uintptr(unsafe.Pointer(&op)))
	if int32(hr) < 0 {
		return "", shellError(hr)
	}
	if op == nil {
		return "", errors.New("Windows 无法建立回收操作")
	}
	defer syscall.SyscallN(op.vt.Release, uintptr(unsafe.Pointer(op)))

	const (
		recycleOnDelete = 0x80000  // FOFX_RECYCLEONDELETE
		earlyFailure    = 0x100000 // FOFX_EARLYFAILURE
		noErrorUI       = 0x400
		silent          = 4
		noConfirmation  = 0x10
	)
	hr, _, _ = syscall.SyscallN(op.vt.SetOperationFlags, uintptr(unsafe.Pointer(op)), recycleOnDelete|earlyFailure|noErrorUI|silent|noConfirmation)
	if int32(hr) < 0 {
		return "", shellError(hr)
	}
	hr, _, _ = syscall.SyscallN(op.vt.DeleteItem, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(item)), uintptr(unsafe.Pointer(sink)))
	if int32(hr) < 0 {
		return "", shellError(hr)
	}
	hr, _, _ = syscall.SyscallN(op.vt.PerformOperations, uintptr(unsafe.Pointer(op)))
	if sink.unsupported && sink.destination == "" {
		return "", ErrUnsupported
	}
	if int32(hr) < 0 {
		return sink.destination, shellError(hr)
	}
	var aborted int32
	hr, _, _ = syscall.SyscallN(op.vt.GetAnyOperationsAborted, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&aborted)))
	if int32(hr) < 0 {
		return sink.destination, shellError(hr)
	}
	if aborted != 0 {
		return sink.destination, errors.New("系统已取消回收")
	}
	// PostDeleteItem may return COPYENGINE_S_DONT_PROCESS_CHILDREN
	// (0x00270008) after a successful recycle. HRESULT is a signed LONG.
	if int32(sink.status) < 0 {
		return sink.destination, shellError(sink.status)
	}
	if sink.destination == "" {
		return "", errors.New("系统未确认回收站位置")
	}
	if info, err := os.Lstat(sink.destination); err != nil || !info.Mode().IsRegular() {
		return sink.destination, errors.New("无法确认回收站中的文件")
	}
	return sink.destination, nil
}

func shellError(hr uintptr) error {
	return fmt.Errorf("Windows 回收失败（HRESULT 0x%08X）", uint32(hr))
}

type progressSink struct {
	vt          *[19]uintptr
	refs        atomic.Uint32
	unsupported bool
	status      uintptr
	destination string
}

func query(s *progressSink, id *windows.GUID, out **progressSink) uintptr {
	if *id != iidUnknown && *id != iidSink {
		*out = nil
		return 0x80004002 // E_NOINTERFACE
	}
	*out = s
	s.refs.Add(1)
	return 0
}

// Veto the operation before the Shell can silently downgrade it to a
// permanent delete (e.g. on a network share).
func beforeDelete(s *progressSink, flags uintptr, _ *shellItem) uintptr {
	const recycleIfPossible = 0x80 // TSF_DELETE_RECYCLE_IF_POSSIBLE
	if flags&recycleIfPossible == 0 {
		s.unsupported = true
		return 0x80004004 // E_ABORT
	}
	return 0
}

// PostDeleteItem supplies a new item only for a recycled file. A successful
// PerformOperations alone cannot prove the file reached the Recycle Bin.
func afterDelete(s *progressSink, _ uintptr, _ *shellItem, status uintptr, dest *shellItem) uintptr {
	s.status = status
	if dest != nil {
		var path *uint16
		const fileSystemPath = 0x80058000 // SIGDN_FILESYSPATH
		hr, _, _ := syscall.SyscallN(dest.vt.GetDisplayName, uintptr(unsafe.Pointer(dest)), fileSystemPath, uintptr(unsafe.Pointer(&path)))
		if int32(hr) >= 0 && path != nil {
			s.destination = windows.UTF16PtrToString(path)
			windows.CoTaskMemFree(unsafe.Pointer(path))
		}
	}
	return 0
}

// IFileOperationProgressSink. Keep one callback per signature for the
// unused notifications, including on 32-bit stdcall.
var (
	ok1             = windows.NewCallback(func(uintptr) uintptr { return 0 })
	ok2             = windows.NewCallback(func(uintptr, uintptr) uintptr { return 0 })
	ok3             = windows.NewCallback(func(uintptr, uintptr, uintptr) uintptr { return 0 })
	ok4             = windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok5             = windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok6             = windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok7             = windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	ok8             = windows.NewCallback(func(uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 })
	progressMethods = [19]uintptr{
		windows.NewCallback(query),
		windows.NewCallback(func(s *progressSink) uintptr { return uintptr(s.refs.Add(1)) }),
		windows.NewCallback(func(s *progressSink) uintptr { return uintptr(s.refs.Add(^uint32(0))) }),
		ok1, ok2, // start, finish
		ok4, ok6, // rename
		ok5, ok7, // move
		ok5, ok7, // copy
		windows.NewCallback(beforeDelete), windows.NewCallback(afterDelete),
		ok4, ok8, // new item
		ok3, ok1, ok1, ok1, // progress and timers
	}
)
