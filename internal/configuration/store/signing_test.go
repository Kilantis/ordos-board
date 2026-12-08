//go:build integration

package store_test

import (
	"bytes"
	"database/sql"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
)

func TestSigningKeySurvivesRestartAndRequiresEncryptionKey(t *testing.T) {
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatal(err)
	}
	master := bytes.Repeat([]byte{7}, 32)
	keys, err := store.NewSigningKeys(database, master)
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.Ensure(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	original, err := keys.Credentials(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var ciphertext []byte
	if err := database.Read(t.Context(), func(tx *sql.Tx) error {
		return tx.QueryRowContext(t.Context(), "SELECT ciphertext FROM outgoing_keys WHERE active = 1").Scan(&ciphertext)
	}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte("PRIVATE KEY")) || bytes.Contains(ciphertext, []byte(original.PrivateKey)) {
		t.Fatal("private key stored in plaintext")
	}
	reopened, err := store.NewSigningKeys(database, master)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Ensure(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	current, err := reopened.Credentials(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if current != original {
		t.Fatal("startup replaced the key")
	}
	public, err := reopened.Public(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	actualPublic, err := access.PublicKeyOf(current)
	if err != nil {
		t.Fatal(err)
	}
	if actualPublic != public.PublicKey {
		t.Fatal("public metadata does not match signer")
	}
	wrong, err := store.NewSigningKeys(database, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.Credentials(t.Context()); err == nil {
		t.Fatal("decrypted with the wrong encryption key")
	}
}

// openSigningKeys builds a key store on a fresh in-memory database.
func openSigningKeys(t *testing.T) *store.SigningKeys {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatal(err)
	}
	keys, err := store.NewSigningKeys(database, bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// publishedIDs reads the keys a receiver would find in the published set.
func publishedIDs(t *testing.T, keys *store.SigningKeys, at time.Time) map[string]bool {
	t.Helper()
	published, err := keys.Published(t.Context(), at)
	if err != nil {
		t.Fatalf("reading the published keys: %v", err)
	}
	ids := map[string]bool{}
	for _, one := range published {
		ids[one.KeyID] = true
	}
	return ids
}

// A token the board signed a moment before a rotation is still in flight and
// still within its five-minute life. Dropping the key that signed it the
// instant the replacement is activated would make the receiver refuse it, so
// the replaced key stays published until no token it signed can be valid.
func TestRetiredKeyStaysPublishedUntilItsTokensExpire(t *testing.T) {
	keys := openSigningKeys(t)
	start := time.Now().UTC()
	if err := keys.Ensure(t.Context(), start); err != nil {
		t.Fatal(err)
	}
	original, err := keys.Public(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := keys.Prepare(t.Context(), "ordos-board", start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	// A second replacement nobody has activated: preparing keys is how a
	// rotation is staged, and retiring one must not discard the others.
	spare, err := keys.Prepare(t.Context(), "ordos-board", start.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	rotated := start.Add(3 * time.Hour)
	if err := keys.Activate(t.Context(), replacement.KeyID, rotated); err != nil {
		t.Fatalf("activating the replacement: %v", err)
	}
	active, err := keys.Public(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if active.KeyID != replacement.KeyID {
		t.Fatalf("the board signs with %s, want the activated %s", active.KeyID, replacement.KeyID)
	}

	published := publishedIDs(t, keys, rotated)
	for what, id := range map[string]string{"replaced": original.KeyID, "activated": replacement.KeyID, "prepared": spare.KeyID} {
		if !published[id] {
			t.Errorf("the %s key %s is not published right after the rotation", what, id)
		}
	}

	// Still inside the window a token signed at the rotation can live in.
	if published = publishedIDs(t, keys, rotated.Add(5*time.Minute+59*time.Second)); !published[original.KeyID] {
		t.Error("the replaced key stopped being published while a token it signed could still be valid")
	}

	// Past it, no token it signed can be accepted anywhere: it is gone, and
	// the keys staged for the next rotation are not.
	published = publishedIDs(t, keys, rotated.Add(6*time.Minute))
	if published[original.KeyID] {
		t.Error("the replaced key is still published after every token it signed expired")
	}
	if !published[replacement.KeyID] || !published[spare.KeyID] {
		t.Errorf("retirement dropped the active or the prepared key: %v", published)
	}
}

// An installation with no active key has no outgoing credentials; that is what
// the sender reports, rather than a failure to read the database.
func TestCredentialsAreEmptyWithoutAnActiveKey(t *testing.T) {
	keys := openSigningKeys(t)
	credentials, err := keys.Credentials(t.Context())
	if err != nil {
		t.Fatalf("reading credentials without a key: %v", err)
	}
	if credentials != (access.ServiceCredentials{}) {
		t.Errorf("got %+v, want no credentials at all", credentials)
	}
}
