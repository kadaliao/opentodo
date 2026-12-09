// Package fonts makes sure Chinese text has a font to draw with.
//
// The interface is written in Chinese. Windows and Android always have a
// font for it; a Linux system may not (a minimal install, or Arch Linux
// without noto-fonts-cjk), and Pango then draws nothing at all where the
// characters are. The Debian and RPM packages and the PKGBUILD depend on
// a font for Chinese (mygo.json); for the archive that install.sh installs,
// Ensure asks fontconfig for a font covering Simplified Chinese at launch
// and, when there is none, registers han.otf: Noto Sans CJK SC Regular cut
// down to the app's own strings and the 3,755 characters of GB2312's
// first level (SIL OFL 1.1, OFL.txt; scripts/linux/han-font.sh makes it),
// renamed "OpenTodo Han". Pango falls back to it as to a system font.
package fonts

import "log"

// Family is the bundled font's family name.
const Family = "OpenTodo Han"

// Ensure registers the bundled font where the system has no font for
// Chinese (Linux), before the app runs. It reports whether it did.
func Ensure() bool {
	return ensure(hanFonts, register)
}

// ensure is Ensure over the system's count of fonts for Simplified Chinese
// (an error when it cannot tell) and the registration: a count of zero
// registers; an error does too, as a font that is there anyway only comes
// after the system's in Pango's fallback.
func ensure(count func() (int, error), reg func() error) bool {
	n, err := count()
	if err == nil && n > 0 {
		return false
	}
	if err != nil && err != errNoQuestion {
		log.Printf("fonts: cannot ask fontconfig (%v); adding the bundled font for Chinese", err)
	} else if err == nil {
		log.Print("fonts: no font for Chinese on this system; using the bundled one (install fonts-noto-cjk or the like for the full set)")
	}
	if err == errNoQuestion {
		return false
	}
	if err := reg(); err != nil {
		log.Print("fonts: ", err)
		return false
	}
	return true
}
