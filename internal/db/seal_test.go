package db_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/moez-rd/coralspace/internal/db"
)

func sealer(t *testing.T, key string) *db.Sealer {
	t.Helper()
	sealer, err := db.NewSealer(base64.StdEncoding.EncodeToString([]byte(key)))
	if err != nil {
		t.Fatal(err)
	}
	return sealer
}

const (
	firstKey  = "0123456789abcdef0123456789abcdef"
	secondKey = "another key, which is as long ..."
)

func TestSealedSecretOpensWithItsKeyOnly(t *testing.T) {
	sealed := sealer(t, firstKey).Seal("hunter2")
	if got, err := sealer(t, firstKey).Open(sealed); err != nil || got != "hunter2" {
		t.Errorf("opened %q, %v", got, err)
	}
	if got, err := sealer(t, secondKey[:32]).Open(sealed); err == nil {
		t.Errorf("another key opened %q", got)
	}
}

func TestSealedSecretDoesNotShowTheSecret(t *testing.T) {
	first, second := sealer(t, firstKey).Seal("hunter2"), sealer(t, firstKey).Seal("hunter2")
	if bytes.Contains(first, []byte("hunter2")) {
		t.Error("the sealed secret holds the secret")
	}
	if bytes.Equal(first[1:], second[1:]) {
		t.Error("the same secret, sealed twice, looks the same")
	}
}

func TestSealedSecretStartsWithItsVersion(t *testing.T) {
	sealed := sealer(t, firstKey).Seal("hunter2")
	if sealed[0] != 1 {
		t.Errorf("version = %d", sealed[0])
	}
	sealed[0] = 2
	if _, err := sealer(t, firstKey).Open(sealed); err == nil || !strings.Contains(err.Error(), "unknown version") {
		t.Errorf("error = %v", err)
	}
}

func TestChangedSecretDoesNotOpen(t *testing.T) {
	sealed := sealer(t, firstKey).Seal("hunter2")
	for i := range sealed {
		changed := bytes.Clone(sealed)
		changed[i] ^= 1
		if got, err := sealer(t, firstKey).Open(changed); err == nil {
			t.Errorf("with byte %d changed, opened %q", i, got)
		}
	}
	for _, short := range [][]byte{nil, {}, sealed[:1], sealed[:len(sealed)-1]} {
		if got, err := sealer(t, firstKey).Open(short); err == nil {
			t.Errorf("%d bytes opened %q", len(short), got)
		}
	}
}

func TestWrongSecretsKeyIsRefusedWithoutShowingIt(t *testing.T) {
	for _, key := range []string{"", "hunter2", "aHVudGVyMg==", strings.Repeat("A", 64)} {
		_, err := db.NewSealer(key)
		if err == nil || !strings.Contains(err.Error(), "32 bytes") {
			t.Errorf("key %q: error = %v", key, err)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("the error shows the key: %v", err)
		}
	}
}
