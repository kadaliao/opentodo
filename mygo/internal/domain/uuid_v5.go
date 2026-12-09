// Ported from apple/OpenTodoKit/Sources/OpenTodoDomain/Efficiency/UUIDv5.swift.
//
// Name-based UUIDs (RFC 9562 version 5: SHA-1 of a namespace and a name),
// for records whose id is worked out from what they are, so two devices
// that make "the same thing" offline make the same id and sync merges them
// into one row. The Dart version uses `Uuid().v5(namespace, name)` from the
// `uuid` package for repeating-task copies; this gives the same ids.
//
//	UUIDv5(HabitCheckinNamespace, habitID+"/2026-11-15")
//
// Swift writes SHA-1 out so its domain depends on Foundation only; Go's
// standard library has it (crypto/sha1). It is used for ids, not for
// anything secret.

package domain

import (
	"crypto/sha1"
	"encoding/hex"
)

// UUIDv5 returns the version 5 UUID of name (its UTF-8 bytes) in namespace
// (a UUID string), lowercase with dashes, like Dart's `Uuid().v5`. It
// panics if namespace isn't a UUID (a programming error, as Swift's
// preconditionFailure). Swift's `uuidV5(namespace:name:)`.
func UUIDv5(namespace, name string) string {
	ns, ok := parseUUID(namespace)
	if !ok {
		panic("not a UUID: " + namespace)
	}
	hash := sha1Digest(append(ns[:], name...))
	hash[6] = hash[6]&0x0F | 0x50
	hash[8] = hash[8]&0x3F | 0x80
	return formatUUID([16]byte(hash[:16]))
}

// sha1Digest is SHA-1 (FIPS 180-4) of message: 20 bytes. Swift's `sha1(_:)`.
func sha1Digest(message []byte) [20]byte { return sha1.Sum(message) }

// formatUUID writes 16 bytes as a lowercase UUID with dashes.
func formatUUID(b [16]byte) string {
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

// parseUUID reads `xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx` (either case), as
// Foundation's `UUID(uuidString:)`.
func parseUUID(s string) (b [16]byte, ok bool) {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return b, false
	}
	digits := s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36]
	if _, err := hex.Decode(b[:], []byte(digits)); err != nil {
		return b, false
	}
	return b, true
}
