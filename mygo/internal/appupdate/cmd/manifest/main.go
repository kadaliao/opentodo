// Command manifest writes the update manifest of a package of the release
// (an APK, a .deb, an .rpm), signed with the key MyGo's archives are signed
// with (mygo/scripts/release.sh):
//
//	MYGO_UPDATER_PRIVATE_KEY=… go run ./internal/appupdate/cmd/manifest \
//	  -public <updates.publicKey> -version 0.11.0 -notes notes.md \
//	  -url https://…/opentodo-0.11.0-arm64-v8a.apk -file opentodo-0.11.0-arm64-v8a.apk \
//	  -o update-android-arm64-v8a.json
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"os"
	"strings"
	"time"

	"github.com/kadaliao/opentodo/mygo/internal/appupdate"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("manifest: ")
	public := flag.String("public", "", "the public key the apps check with")
	version := flag.String("version", "", "the version")
	notes := flag.String("notes", "", "a file with the release notes")
	url := flag.String("url", "", "where the file will be")
	file := flag.String("file", "", "the package")
	out := flag.String("o", "", "the manifest to write")
	flag.Parse()
	if err := write(*public, *version, *notes, *url, *file, *out); err != nil {
		log.Fatal(err)
	}
}

func write(public, version, notes, url, file, out string) error {
	key, err := appupdate.ParsePrivateKey(os.Getenv("MYGO_UPDATER_PRIVATE_KEY"))
	if err != nil {
		return errors.New("MYGO_UPDATER_PRIVATE_KEY is not an update private key")
	}
	pub, err := appupdate.ParsePublicKey(public)
	if err != nil {
		return err
	}
	if !pub.Equal(key.Public()) {
		return errors.New("the private key isn't the public key's: no installed app would take the update")
	}
	text, err := os.ReadFile(notes)
	if err != nil {
		return err
	}
	digest, size, err := appupdate.Digest(file)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(appupdate.Manifest{Version: version, Notes: strings.TrimSpace(string(text)), Date: time.Now().UTC().Format(time.RFC3339),
		URL: url, Size: size, Signature: appupdate.Sign(key, digest)}); err != nil {
		return err
	}
	// What the app would refuse isn't written.
	if _, err := appupdate.ReadManifest(bytes.NewReader(b.Bytes())); err != nil {
		return err
	}
	return os.WriteFile(out, b.Bytes(), 0o644)
}
