// The key pair that signs the Mac app's updates (docs/apple.md, 自动更新),
// in Sparkle's own format (base64 of the 32-byte ed25519 seed), without
// going through a keychain as Sparkle's generate_keys does:
//
//     swift scripts/update-key.swift new <file>      writes a new private key
//                                                    (0600; never overwrites)
//     swift scripts/update-key.swift public <file>   prints its public half,
//                                                    OT_UPDATE_KEY in project.yml

import CryptoKit
import Foundation

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

let arguments = CommandLine.arguments.dropFirst()
guard arguments.count == 2, let command = arguments.first, let path = arguments.last else {
    fail("usage: swift update-key.swift new|public <file>")
}

switch command {
case "new":
    let text = Curve25519.Signing.PrivateKey().rawRepresentation.base64EncodedString()
    let fd = open(path, O_WRONLY | O_CREAT | O_EXCL, 0o600)
    guard fd >= 0 else { fail("can't create \(path): \(String(cString: strerror(errno)))") }
    let file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
    do { try file.write(contentsOf: Data(text.utf8)) } catch { fail("can't write \(path): \(error)") }
case "public":
    guard let text = try? String(contentsOfFile: path, encoding: .utf8),
          let seed = Data(base64Encoded: text.trimmingCharacters(in: .whitespacesAndNewlines)),
          let key = try? Curve25519.Signing.PrivateKey(rawRepresentation: seed)
    else { fail("\(path) isn't an update key") }
    print(key.publicKey.rawRepresentation.base64EncodedString())
default:
    fail("usage: swift update-key.swift new|public <file>")
}
