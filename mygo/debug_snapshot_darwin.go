//go:build otdebug && darwin

package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// snapshotWindow captures the window into a PNG once it has settled: two
// pictures in a row the same, 15 at most, as scripts/mac/shot.sh does. The
// app captures its own window, which it always may: `screencapture` needs
// the screen recording permission.
func snapshotWindow(w *mygo.Window, out string) error {
	capture, err := windowCapturer()
	if err != nil {
		return err
	}
	// Under another name until it is whole: shot.sh waits for out.
	part := filepath.Join(filepath.Dir(out), ".part-"+filepath.Base(out))
	defer os.Remove(part)
	time.Sleep(2 * time.Second)
	var last []byte
	for range 15 {
		mygo.RunOnMain(func() { err = capture(w, part) })
		if err != nil {
			return err
		}
		now, err := os.ReadFile(part)
		if err != nil {
			return err
		}
		if bytes.Equal(now, last) {
			break
		}
		last = now
		time.Sleep(time.Second)
	}
	return os.Rename(part, out)
}

// windowCapturer looks up what a capture needs: CoreGraphics' picture of
// one window, ImageIO to write it.
func windowCapturer() (func(w *mygo.Window, out string) error, error) {
	const frameworks = "/System/Library/Frameworks/"
	cg, err := purego.Dlopen(frameworks+"CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	io, err := purego.Dlopen(frameworks+"ImageIO.framework/ImageIO", purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	cf, err := purego.Dlopen(frameworks+"CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	type rect struct{ X, Y, W, H float64 }
	var (
		windowImage       func(bounds rect, list, window, image uint32) uintptr
		destinationForURL func(url, kind uintptr, count uint, options uintptr) uintptr
		addImage          func(dest, image, properties uintptr)
		finalize          func(dest uintptr) bool
		release           func(uintptr)
	)
	// Not in the SDK any more, still in the system: ScreenCaptureKit, its
	// replacement, wants the permission even for the app's own windows.
	if _, err := purego.Dlsym(cg, "CGWindowListCreateImage"); err != nil {
		return nil, err
	}
	purego.RegisterLibFunc(&windowImage, cg, "CGWindowListCreateImage")
	purego.RegisterLibFunc(&destinationForURL, io, "CGImageDestinationCreateWithURL")
	purego.RegisterLibFunc(&addImage, io, "CGImageDestinationAddImage")
	purego.RegisterLibFunc(&finalize, io, "CGImageDestinationFinalize")
	purego.RegisterLibFunc(&release, cf, "CFRelease")
	null := rect{X: math.Inf(1), Y: math.Inf(1)} // CGRectNull: the window's own bounds

	return func(w *mygo.Window, out string) error {
		number := objc.Send[int](objc.ID(w.NativeHandle()), objc.RegisterName("windowNumber"))
		const includingWindow, ignoreFraming = 1 << 3, 1 << 0
		image := windowImage(null, includingWindow, uint32(number), ignoreFraming)
		if image == 0 {
			return fmt.Errorf("window %d can't be captured", number)
		}
		defer release(image)
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), nsString(out))
		dest := destinationForURL(uintptr(url), uintptr(nsString("public.png")), 1, 0)
		if dest == 0 {
			return fmt.Errorf("can't write %s", out)
		}
		defer release(dest)
		addImage(dest, image, 0)
		if !finalize(dest) {
			return fmt.Errorf("can't write %s", out)
		}
		return nil
	}, nil
}

func nsString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}
