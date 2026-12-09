// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Ids.swift.
//
// Record ids, as the Flutter version makes them (package:uuid): new rows
// get a time-ordered UUID v7; a finished occurrence of a repeating task
// gets a UUID v5 derived from the task and its date, so two devices
// finishing the same occurrence offline end up with one copy. Lowercase
// text, like Dart's. UUID v5 is the domain's UUIDv5.

package data

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// OccurrenceNamespace is the namespace of the occurrence ids
// (`_occurrenceNamespace` in repo.dart).
const OccurrenceNamespace = "b3e0b216-dc4f-4498-98bb-c1e895f8613a"

// NewID returns a new id: UUID v7 (48-bit Unix milliseconds of now, then
// random bits). Swift's `Ids.newId(now:)`; pass time.Now() for its default.
func NewID(now time.Time) string {
	var b [16]byte
	ms := uint64(max(0, now.UnixMilli()))
	for i := range 6 {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	rand.Read(b[6:])
	b[6] = b[6]&0x0F | 0x70
	b[8] = b[8]&0x3F | 0x80
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

// OccurrenceID is the id of the finished copy of id's occurrence on dueDate
// (`null` in the name when there is none, as Dart writes it).
func OccurrenceID(id string, dueDate domain.Opt[domain.Day]) string {
	key := "null"
	if d, ok := dueDate.Get(); ok {
		key = d.Key()
	}
	return domain.UUIDv5(OccurrenceNamespace, id+"/"+key)
}
