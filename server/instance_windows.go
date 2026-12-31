//go:build windows

package main

// Single-instance guard for Windows. The first Ym_Bridge creates a
// named mutex and a named show-window event and keeps both for its
// whole life (including while hidden in the tray). Launching
// Ym_Bridge again finds the mutex already there, signals the event
// so the running window comes to the front, and exits quietly —
// no second server, no "port busy" error. Object names keep the
// exact Ym_Bridge capitalisation.

import (
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	singleInstanceMutexName = `Local\Ym_Bridge.SingleInstance`
	showWindowEventName     = `Local\Ym_Bridge.ShowWindow`
	errorAlreadyExists      = 183
	infiniteWait            = 0xFFFFFFFF
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW   = kernel32.NewProc("CreateMutexW")
	procCreateEventW   = kernel32.NewProc("CreateEventW")
	procSetEvent       = kernel32.NewProc("SetEvent")
	procWaitForSingle  = kernel32.NewProc("WaitForSingleObject")
	procCloseHandle    = kernel32.NewProc("CloseHandle")
	showWindowMu       sync.Mutex
	showWindowCallback func()
	instanceHandles    []uintptr // kept open for the process lifetime
)

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// registerShowWindow is called by the GUI once its window exists; a
// later launch signals the event and this runs (the GUI marshals it
// onto its own thread).
func registerShowWindow(fn func()) {
	showWindowMu.Lock()
	showWindowCallback = fn
	showWindowMu.Unlock()
}

func fireShowWindow() {
	showWindowMu.Lock()
	fn := showWindowCallback
	showWindowMu.Unlock()
	if fn != nil {
		fn()
	}
}

// acquireSingleInstance returns primary=false when another Ym_Bridge
// is already running (its window has been asked to show itself).
// On any unexpected failure it fails open as primary, so a broken
// mutex can never stop Ym_Bridge from starting; the port check in
// main still protects the server itself.
func acquireSingleInstance() (primary bool, release func()) {
	noop := func() {}
	mutex, _, errno := procCreateMutexW.Call(0, 0,
		uintptr(unsafe.Pointer(utf16Ptr(singleInstanceMutexName))))
	if mutex == 0 {
		return true, noop
	}
	already := errno == syscall.Errno(errorAlreadyExists)
	if already && os.Getenv("YMBRIDGE_AFTER_UPDATE") != "" {
		// Self-update restart: the old process is exiting and still
		// holds the mutex for a moment. Wait for it instead of
		// signalling its window and quitting (the normal second-
		// launch behaviour), retrying for up to ~10 seconds.
		for i := 0; i < 40 && already; i++ {
			procCloseHandle.Call(mutex)
			time.Sleep(250 * time.Millisecond)
			mutex, _, errno = procCreateMutexW.Call(0, 0,
				uintptr(unsafe.Pointer(utf16Ptr(singleInstanceMutexName))))
			if mutex == 0 {
				return true, noop
			}
			already = errno == syscall.Errno(errorAlreadyExists)
		}
	}

	// Auto-reset event: one signal wakes the waiter once, and a
	// signal sent before the GUI registered still wakes the first
	// wait, so an early second launch is never lost.
	event, _, _ := procCreateEventW.Call(0, 0, 0,
		uintptr(unsafe.Pointer(utf16Ptr(showWindowEventName))))
	if already {
		if event != 0 {
			procSetEvent.Call(event)
			procCloseHandle.Call(event)
		}
		procCloseHandle.Call(mutex)
		return false, noop
	}
	instanceHandles = append(instanceHandles, mutex)
	if event != 0 {
		instanceHandles = append(instanceHandles, event)
		go func() {
			for {
				r, _, _ := procWaitForSingle.Call(event, infiniteWait)
				if r != 0 { // WAIT_OBJECT_0 == 0; anything else: stop
					return
				}
				fireShowWindow()
			}
		}()
	}
	return true, func() {
		for _, h := range instanceHandles {
			procCloseHandle.Call(h)
		}
		instanceHandles = nil
	}
}
