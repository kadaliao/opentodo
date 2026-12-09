//go:build !linux || android

package fonts

import "errors"

// errNoQuestion is hanFonts' answer where there is nothing to ask: the
// system always has a font for Chinese.
var errNoQuestion = errors.New("no fontconfig here")

func hanFonts() (int, error) { return 0, errNoQuestion }
func register() error        { return nil }
