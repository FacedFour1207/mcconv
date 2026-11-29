package gui

import (
	"reflect"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// Drag and drop: a web page never sees the paths of dropped files. The page
// posts them with chrome.webview.postMessageWithAdditionalObjects, and
// WebView2 hands them to the host as ICoreWebView2File objects, whose path
// is read here. go-webview2 keeps the ICoreWebView2 to itself, so it is
// taken from its fields, and a second WebMessageReceived handler is added
// beside the one the library uses for the bindings.

const dropMessage = "mcconv-drop"

// vtable positions (IUnknown is 0..2)
const (
	vtAddWebMessageReceived  = 34 // ICoreWebView2
	vtTryGetWebMessageString = 5  // ICoreWebView2WebMessageReceivedEventArgs
	vtGetAdditionalObjects   = 6  // ...EventArgs2 (derived from the above)
	vtCollectionCount        = 3  // ICoreWebView2ObjectCollectionView
	vtCollectionValueAt      = 4
	vtFilePath               = 3 // ICoreWebView2File
	vtRelease                = 2
)

type comHandler struct{ vtbl *[4]uintptr }

var (
	dropHandler *comHandler    // kept for the life of the window
	onDrop      func([]string) // receives the dropped paths
)

// coreWebView2 returns the ICoreWebView2 of a go-webview2 window (0 if the
// library's layout is not the expected one).
func coreWebView2(w webview2.WebView) uintptr {
	v := reflect.ValueOf(w)
	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		return 0
	}
	b := v.Elem().FieldByName("browser")
	if !b.IsValid() || b.Kind() != reflect.Interface || b.IsNil() {
		return 0
	}
	c := b.Elem()
	if c.Kind() != reflect.Ptr || c.Elem().Kind() != reflect.Struct {
		return 0
	}
	wv := c.Elem().FieldByName("webview")
	if !wv.IsValid() || wv.Kind() != reflect.Ptr || wv.IsNil() {
		return 0
	}
	return wv.Pointer()
}

// hookDrops makes dropped files reach f. It reports whether it could.
func hookDrops(w webview2.WebView, f func([]string)) bool {
	core := coreWebView2(w)
	if core == 0 {
		return false
	}
	onDrop = f
	dropHandler = &comHandler{vtbl: &[4]uintptr{
		syscall.NewCallback(func(this, riid uintptr, ppv *uintptr) uintptr {
			*ppv = this
			return 0
		}),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(this, sender, args uintptr) uintptr {
			readDrop(args)
			return 0
		}),
	}}
	var token int64
	hr := comCall(core, vtAddWebMessageReceived, uintptr(unsafe.Pointer(dropHandler)), uintptr(unsafe.Pointer(&token)))
	return hr == 0
}

func readDrop(args uintptr) {
	var msg *uint16
	if comCall(args, vtTryGetWebMessageString, uintptr(unsafe.Pointer(&msg))) != 0 || msg == nil {
		return
	}
	s := windows.UTF16PtrToString(msg)
	windows.CoTaskMemFree(unsafe.Pointer(msg))
	if s != dropMessage {
		return // a binding call, handled by the library
	}
	var coll uintptr
	if comCall(args, vtGetAdditionalObjects, uintptr(unsafe.Pointer(&coll))) != 0 || coll == 0 {
		return
	}
	defer comCall(coll, vtRelease)
	var n uint32
	if comCall(coll, vtCollectionCount, uintptr(unsafe.Pointer(&n))) != 0 {
		return
	}
	var paths []string
	for i := uint32(0); i < n && i < 16; i++ {
		var obj uintptr
		if comCall(coll, vtCollectionValueAt, uintptr(i), uintptr(unsafe.Pointer(&obj))) != 0 || obj == 0 {
			continue
		}
		var p *uint16
		if comCall(obj, vtFilePath, uintptr(unsafe.Pointer(&p))) == 0 && p != nil {
			paths = append(paths, windows.UTF16PtrToString(p))
			windows.CoTaskMemFree(unsafe.Pointer(p))
		}
		comCall(obj, vtRelease)
	}
	if len(paths) > 0 && onDrop != nil {
		onDrop(paths)
	}
}
