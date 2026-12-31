package catalog

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"uuid"

	"github.com/moez-rd/coralspace/internal/storage"
)

// A storage key names its folder twice, in a policy of at most 2048 bytes.
const maxLocation = 512

// Without * and ?, which stand for any text in a key's policy, and $, which starts a variable there. RustFS keeps each
// part as a file's name, which has at most 255 characters.
var validPathPart = regexp.MustCompile(`^[A-Za-z0-9_.=-]{1,255}$`)

func (in opened) locationOf(namespace string) string {
	return "s3://" + in.bucket + "/" + namespace
}

// A table made again gets another place, which no key for the dropped one opens.
func (in opened) newLocation(namespace, table string) string {
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	return in.locationOf(namespace) + "/" + table + "-" + hex.EncodeToString(suffix)
}

func (in opened) checkLocation(namespace, location string) (string, error) {
	location = strings.TrimSuffix(location, "/")
	if len(location) > maxLocation {
		return "", badRequest(fmt.Sprintf("a table's location has at most %d characters", maxLocation))
	}
	return location, in.checkPlace(namespace, location)
}

// Whoever may write to the namespace gets keys for what it names as a table's place, so none may lie outside.
func (in opened) checkPlace(namespace, place string) error {
	path, inside := strings.CutPrefix(place, in.locationOf(namespace)+"/")
	if !inside {
		return badRequest(fmt.Sprintf("%q lies outside the namespace's place, %s/", place, in.locationOf(namespace)))
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == "." || part == ".." || !validPathPart.MatchString(part) {
			return badRequest(fmt.Sprintf("%q is no place for a table: each part of its path has 1 to 255 letters, digits, _, -, . and =", place))
		}
	}
	return nil
}

// Numbered after the file that it replaces, unless that one, which a client registered, has no number.
func newMetadataLocation(location, replaces string) string {
	version := 0
	number, _, _ := strings.Cut(path.Base(replaces), "-")
	if last, err := strconv.Atoi(number); err == nil {
		version = last + 1
	}
	return fmt.Sprintf("%s/metadata/%05d-%s.metadata.json", location, version, uuid.New())
}

func folderAt(location string) storage.Folder {
	bucket, path, _ := strings.Cut(strings.TrimPrefix(location, "s3://"), "/")
	return storage.Folder{Bucket: bucket, Path: path}
}
