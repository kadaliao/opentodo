//go:build !darwin || ios

package icons

import "image"

// rasterSymbol: this system has no SF Symbols.
func rasterSymbol(string, float64, float64, int) (*image.Alpha, bool) { return nil, false }
