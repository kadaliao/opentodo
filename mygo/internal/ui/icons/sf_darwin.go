//go:build darwin && !ios

package icons

import (
	"image"
	"runtime"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// The SF Symbols of the running macOS, drawn by AppKit: nothing of Apple's
// artwork is in the app (as MyGo's sfsymbols plugin). Only the coverage is
// kept, as the mask of an icon (sf.go).

type cgRect struct {
	_          structs.HostLayout
	X, Y, W, H float64
}

type nsSize struct {
	_    structs.HostLayout
	W, H float64
}

var mac struct {
	once         sync.Once
	ok           bool
	space        func() uintptr
	releaseSpace func(uintptr)
	bitmap       func(data unsafe.Pointer, w, h, bits, row, space uintptr, info uint32) uintptr
	releaseCtx   func(uintptr)
	draw         func(ctx uintptr, r cgRect, img uintptr)
	width        func(img uintptr) uintptr
	height       func(img uintptr) uintptr
	size         func(obj objc.ID, sel objc.SEL) nsSize
	push         func() uintptr
	pop          func(uintptr)
}

func loadMac() bool {
	mac.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL); err != nil {
			return
		}
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&mac.space, cg, "CGColorSpaceCreateDeviceRGB")
		purego.RegisterLibFunc(&mac.releaseSpace, cg, "CGColorSpaceRelease")
		purego.RegisterLibFunc(&mac.bitmap, cg, "CGBitmapContextCreate")
		purego.RegisterLibFunc(&mac.releaseCtx, cg, "CGContextRelease")
		purego.RegisterLibFunc(&mac.draw, cg, "CGContextDrawImage")
		purego.RegisterLibFunc(&mac.width, cg, "CGImageGetWidth")
		purego.RegisterLibFunc(&mac.height, cg, "CGImageGetHeight")
		purego.RegisterLibFunc(&mac.size, lib, "objc_msgSend")
		purego.RegisterLibFunc(&mac.push, lib, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&mac.pop, lib, "objc_autoreleasePoolPop")
		mac.ok = true
	})
	return mac.ok
}

func nsString(s string) objc.ID {
	b := []byte(s)
	if len(b) == 0 {
		b = []byte{0}
	}
	str := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("alloc"))
	return objc.Send[objc.ID](str, objc.RegisterName("initWithBytes:length:encoding:"), unsafe.Pointer(&b[0]), uintptr(len(s)), uintptr(4))
}

// rasterSymbol draws the symbol name at point size pt, weight w (AppKit's
// NSFontWeight), at scale pixels per point: its coverage, as large as
// the symbol's image is at that size. ok is false where the system has no
// such symbol.
func rasterSymbol(name string, pt float64, w float64, scale int) (cov *image.Alpha, ok bool) {
	if !loadMac() {
		return nil, false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := mac.push()
	defer mac.pop(pool)

	str := nsString(name)
	defer objc.Send[objc.ID](str, objc.RegisterName("release"))
	img := objc.Send[objc.ID](objc.ID(objc.GetClass("NSImage")), objc.RegisterName("imageWithSystemSymbolName:accessibilityDescription:"), str, objc.ID(0))
	if img == 0 {
		return nil, false
	}
	// AppKit draws the image at the screen's scale: ask for the size that
	// comes out at scale pixels a point, and copy its pixels one to one
	// (scaling them down blurs the strokes).
	want := pt * float64(scale)
	var cgImage objc.ID
	var pw, ph int
	for try := range 2 {
		cfg := objc.Send[objc.ID](objc.ID(objc.GetClass("NSImageSymbolConfiguration")), objc.RegisterName("configurationWithPointSize:weight:"), want, w)
		sized := objc.Send[objc.ID](img, objc.RegisterName("imageWithSymbolConfiguration:"), cfg)
		if sized == 0 {
			return nil, false
		}
		sz := mac.size(sized, objc.RegisterName("size"))
		cgImage = objc.Send[objc.ID](sized, objc.RegisterName("CGImageForProposedRect:context:hints:"), uintptr(0), uintptr(0), uintptr(0))
		if cgImage == 0 || sz.W <= 0 || sz.H <= 0 {
			return nil, false
		}
		pw, ph = int(mac.width(uintptr(cgImage))), int(mac.height(uintptr(cgImage)))
		perPoint := float64(pw) / sz.W
		if perPoint < 1.01 || try == 1 {
			break
		}
		want = pt * float64(scale) / perPoint
	}
	pix := make([]byte, pw*ph*4)
	space := mac.space()
	const premultipliedLast, byteOrder32Big = 1, 4 << 12
	ctx := mac.bitmap(unsafe.Pointer(&pix[0]), uintptr(pw), uintptr(ph), 8, uintptr(pw*4), space, premultipliedLast|byteOrder32Big)
	mac.releaseSpace(space)
	if ctx == 0 {
		return nil, false
	}
	mac.draw(ctx, cgRect{W: float64(pw), H: float64(ph)}, uintptr(cgImage))
	mac.releaseCtx(ctx)
	runtime.KeepAlive(pix)
	cov = image.NewAlpha(image.Rect(0, 0, pw, ph))
	for i := 0; i < pw*ph; i++ {
		cov.Pix[i] = pix[i*4+3]
	}
	return cov, true
}
