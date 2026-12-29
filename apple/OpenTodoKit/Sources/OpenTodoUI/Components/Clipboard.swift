// Text on the system clipboard.

#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// Puts `text` on the clipboard in place of what is there.
func copyText(_ text: String) {
    #if os(macOS)
    NSPasteboard.general.clearContents()
    NSPasteboard.general.setString(text, forType: .string)
    #else
    UIPasteboard.general.string = text
    #endif
}
