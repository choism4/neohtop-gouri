//go:build darwin

package main

import (
	"fmt"
	"runtime"
	"structs"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const nsUTF8StringEncoding = uintptr(4)

type objcPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

type objcSize struct {
	_      structs.HostLayout
	Width  float64
	Height float64
}

type objcRect struct {
	_      structs.HostLayout
	Origin objcPoint
	Size   objcSize
}

func makeObjCPoint(x, y float64) objcPoint { return objcPoint{X: x, Y: y} }
func makeObjCSize(w, h float64) objcSize   { return objcSize{Width: w, Height: h} }
func makeObjCRect(x, y, w, h float64) objcRect {
	return objcRect{
		Origin: objcPoint{X: x, Y: y},
		Size:   objcSize{Width: w, Height: h},
	}
}

var (
	objcLoadOnce sync.Once
	objcLoadErr  error

	fnAutoreleasePoolPush func() uintptr
	fnAutoreleasePoolPop  func(uintptr)
	fnObjCRetain          func(pureobjc.ID) pureobjc.ID
	fnObjCRelease         func(pureobjc.ID)

	fnMsgSendBoolNoArgs    func(pureobjc.ID, pureobjc.SEL) bool
	fnMsgSendUintptrNoArgs func(pureobjc.ID, pureobjc.SEL) uintptr
	fnMsgSendBoolOneSEL    func(pureobjc.ID, pureobjc.SEL, pureobjc.SEL) bool

	fnDispatchAsyncF   func(queue uintptr, context uintptr, work uintptr)
	dispatchMainQ      uintptr
	dispatchTrampoline uintptr
	dispatchMu         sync.Mutex
	dispatchNextID     atomic.Uintptr
	dispatchFuncs      = make(map[uintptr]func())

	objcSelCache sync.Map // map[string]pureobjc.SEL
)

func loadObjCFrameworks() error {
	objcLoadOnce.Do(func() {
		libObjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			objcLoadErr = fmt.Errorf("dlopen libobjc.A.dylib: %w", err)
			return
		}
		libSystem, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			objcLoadErr = fmt.Errorf("dlopen libSystem.B.dylib: %w", err)
			return
		}
		for _, fw := range []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			"/System/Library/Frameworks/Cocoa.framework/Cocoa",
		} {
			if _, err := purego.Dlopen(fw, purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
				objcLoadErr = fmt.Errorf("dlopen %s: %w", fw, err)
				return
			}
		}

		msgSendFn, err := purego.Dlsym(libObjc, "objc_msgSend")
		if err != nil {
			objcLoadErr = fmt.Errorf("dlsym objc_msgSend: %w", err)
			return
		}
		purego.RegisterFunc(&fnMsgSendBoolNoArgs, msgSendFn)
		purego.RegisterFunc(&fnMsgSendUintptrNoArgs, msgSendFn)
		purego.RegisterFunc(&fnMsgSendBoolOneSEL, msgSendFn)

		purego.RegisterLibFunc(&fnAutoreleasePoolPush, libObjc, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&fnAutoreleasePoolPop, libObjc, "objc_autoreleasePoolPop")
		purego.RegisterLibFunc(&fnObjCRetain, libObjc, "objc_retain")
		purego.RegisterLibFunc(&fnObjCRelease, libObjc, "objc_release")

		dispatchMainQ, err = purego.Dlsym(libSystem, "_dispatch_main_q")
		if err != nil {
			objcLoadErr = fmt.Errorf("dlsym _dispatch_main_q: %w", err)
			return
		}
		dispatchAsyncFn, err := purego.Dlsym(libSystem, "dispatch_async_f")
		if err != nil {
			objcLoadErr = fmt.Errorf("dlsym dispatch_async_f: %w", err)
			return
		}
		purego.RegisterFunc(&fnDispatchAsyncF, dispatchAsyncFn)
		dispatchTrampoline = purego.NewCallback(func(id uintptr) {
			dispatchMu.Lock()
			fn := dispatchFuncs[id]
			delete(dispatchFuncs, id)
			dispatchMu.Unlock()
			if fn != nil {
				objcAutoreleasePool(fn)
			}
		})
	})
	return objcLoadErr
}

func objcSel(name string) pureobjc.SEL {
	if v, ok := objcSelCache.Load(name); ok {
		return v.(pureobjc.SEL)
	}
	s := pureobjc.RegisterName(name)
	actual, _ := objcSelCache.LoadOrStore(name, s)
	return actual.(pureobjc.SEL)
}

func objcClass(name string) pureobjc.Class {
	_ = loadObjCFrameworks()
	return pureobjc.GetClass(name)
}

func objcRetain(id pureobjc.ID) pureobjc.ID {
	if id == 0 {
		return 0
	}
	_ = loadObjCFrameworks()
	return fnObjCRetain(id)
}

func objcRelease(id pureobjc.ID) {
	if id == 0 {
		return
	}
	_ = loadObjCFrameworks()
	fnObjCRelease(id)
}

func objcAutoreleasePool(fn func()) {
	if fn == nil {
		return
	}
	_ = loadObjCFrameworks()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := fnAutoreleasePoolPush()
	defer fnAutoreleasePoolPop(pool)
	fn()
}

func objcNSString(s string) pureobjc.ID {
	_ = loadObjCFrameworks()
	cls := pureobjc.ID(pureobjc.GetClass("NSString"))
	if cls == 0 {
		return 0
	}
	if len(s) == 0 {
		return cls.Send(objcSel("string"))
	}
	str := cls.Send(objcSel("alloc")).Send(
		objcSel("initWithBytes:length:encoding:"),
		unsafe.Pointer(unsafe.StringData(s)),
		uintptr(len(s)),
		nsUTF8StringEncoding,
	)
	runtime.KeepAlive(s)
	if str == 0 {
		return 0
	}
	return str.Send(objcSel("autorelease"))
}

func objcRespondsToSelector(id pureobjc.ID, sel pureobjc.SEL) bool {
	if id == 0 {
		return false
	}
	_ = loadObjCFrameworks()
	return fnMsgSendBoolOneSEL(id, objcSel("respondsToSelector:"), sel)
}

func objcSendUintptr(id pureobjc.ID, sel pureobjc.SEL) uintptr {
	if id == 0 {
		return 0
	}
	_ = loadObjCFrameworks()
	return fnMsgSendUintptrNoArgs(id, sel)
}

func objcSendRect(id pureobjc.ID, sel pureobjc.SEL) objcRect {
	if id == 0 {
		return objcRect{}
	}
	_ = loadObjCFrameworks()
	return pureobjc.Send[objcRect](id, sel)
}

func objcSendRectWithRect(id pureobjc.ID, sel pureobjc.SEL, r objcRect) objcRect {
	if id == 0 {
		return objcRect{}
	}
	_ = loadObjCFrameworks()
	return pureobjc.Send[objcRect](id, sel, r)
}

func objcIsMainThread() bool {
	_ = loadObjCFrameworks()
	nsThread := pureobjc.ID(pureobjc.GetClass("NSThread"))
	return fnMsgSendBoolNoArgs(nsThread, objcSel("isMainThread"))
}

func objcDispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	if err := loadObjCFrameworks(); err != nil {
		panic(err)
	}
	if objcIsMainThread() {
		objcAutoreleasePool(fn)
		return
	}
	done := make(chan struct{})
	var panicVal any
	id := dispatchNextID.Add(1)
	if id == 0 {
		id = dispatchNextID.Add(1)
	}
	dispatchMu.Lock()
	dispatchFuncs[id] = func() {
		defer func() {
			panicVal = recover()
			close(done)
		}()
		fn()
	}
	dispatchMu.Unlock()
	fnDispatchAsyncF(dispatchMainQ, id, dispatchTrampoline)
	<-done
	if panicVal != nil {
		panic(panicVal)
	}
}
