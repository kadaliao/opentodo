//go:build linux && !android

package fonts

import (
	_ "embed"
	"errors"
	"sync"

	"github.com/ebitengine/purego"
	mui "github.com/egoist/mygo/ui"
)

//go:embed han.otf
var han []byte

// errNoQuestion is never returned on Linux.
var errNoQuestion = errors.New("unused")

var fc struct {
	once            sync.Once
	err             error
	init            func() int32
	nameParse       func(name string) uintptr
	objectSetCreate func() uintptr
	objectSetAdd    func(os uintptr, object string) int32
	// fontList returns an FcFontSet, which starts with int nfont.
	fontList                     func(config, pattern, os uintptr) *int32
	fontSetDestroy               func(fs *int32)
	objectSetDestroy, patDestroy func(p uintptr)
}

func loadFontconfig() error {
	fc.once.Do(func() {
		lib, err := purego.Dlopen("libfontconfig.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			fc.err = err
			return
		}
		for name, fn := range map[string]any{
			"FcInit": &fc.init, "FcNameParse": &fc.nameParse, "FcObjectSetCreate": &fc.objectSetCreate,
			"FcObjectSetAdd": &fc.objectSetAdd, "FcFontList": &fc.fontList, "FcFontSetDestroy": &fc.fontSetDestroy,
			"FcObjectSetDestroy": &fc.objectSetDestroy, "FcPatternDestroy": &fc.patDestroy,
		} {
			sym, err := purego.Dlsym(lib, name)
			if err != nil {
				fc.err = err
				return
			}
			purego.RegisterFunc(fn, sym)
		}
	})
	return fc.err
}

// hanFonts counts the fonts fontconfig has for Simplified Chinese
// (FcFontList of ":lang=zh-cn"), as Pango's fallback sees them: the
// current configuration, FONTCONFIG_FILE's when it is set.
func hanFonts() (int, error) {
	if err := loadFontconfig(); err != nil {
		return 0, err
	}
	if fc.init() == 0 {
		return 0, errors.New("FcInit failed")
	}
	pat := fc.nameParse(":lang=zh-cn")
	if pat == 0 {
		return 0, errors.New("FcNameParse failed")
	}
	defer fc.patDestroy(pat)
	os := fc.objectSetCreate()
	defer fc.objectSetDestroy(os)
	fc.objectSetAdd(os, "family")
	set := fc.fontList(0, pat, os)
	if set == nil {
		return 0, errors.New("FcFontList failed")
	}
	defer fc.fontSetDestroy(set)
	return int(*set), nil
}

func register() error { return mui.RegisterFont(han, Family) }
