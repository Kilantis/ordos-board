// Package disk stores each key in a flat file named by its SHA-256 hash. Keys
// never become filesystem paths, and parent and descendant keys can coexist.
// A separate Bolt database indexes keys for listings; reads open hashes directly.
//
// Writes durably publish data before indexing it. A crash between those steps
// can leave unlisted data rather than an index entry for unwritten data.
// Deletion also removes data first: a crash can leave a stale index entry that
// a retry repairs, instead of undiscoverable data. Temporary uploads left by a
// crash are removed on Open; complete unindexed objects remain intact.
//
// Open creates the files subdirectory. Later writes do not recreate a missing
// directory, so storage loss is reported. Context parameters match the bucket
// interface; this backend does not cancel filesystem calls itself.
package disk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.etcd.io/bbolt"
)

const (
	// fileMode restricts stored artifacts and logs to the server's owner.
	// Executable permissions belong inside artifact archives, not on store files.
	fileMode = 0o600

	// directoryMode permits only the server's owner to traverse the files directory.
	directoryMode = 0o700

	// filesDirectory separates objects from the key index and other root files.
	filesDirectory = "files"

	// indexFilename stores listing keys beside the objects, never as an object.
	indexFilename = "listing.db"

	// defaultWait bounds startup when another process holds the index lock,
	// while allowing a stopping server time to release it. Five seconds is the
	// application default, not a guarantee about shutdown time.
	defaultWait = 5 * time.Second
)

// keysBucket isolates the listing index from any other Bolt data.
var keysBucket = []byte("keys")

// Store provides concurrent access to a local object directory and key index.
type Store struct {
	// directory is the configured root; objects contains its object files.
	// Neither path is exposed in runtime errors.
	directory, objects string

	// keys indexes object keys for listings and publication bookkeeping.
	keys *bbolt.DB

	// commitMu serializes publication/deletion with index updates so racing
	// writes and deletes cannot leave stale entries. Content transfer is outside it.
	commitMu sync.Mutex
}

// Open requires an existing root directory, creates its object directory, and
// opens the key index. A zero waiting duration uses defaultWait because Bolt
// interprets zero as waiting indefinitely, not an immediate lock attempt.
func Open(path string, wait time.Duration) (*Store, error) {
	if path == "" {
		return nil, errors.New("field path: storage directory is required")
	}
	if wait < 0 {
		return nil, fmt.Errorf("field wait: index lock timeout must be nonnegative, got %s", wait)
	}
	if wait == 0 {
		wait = defaultWait
	}
	store := &Store{directory: path, objects: filepath.Join(path, filesDirectory)}
	if err := store.checkFolder(); err != nil {
		return nil, fmt.Errorf("opening store at %s: %w", path, err)
	}
	if err := store.prepareDirectory(); err != nil {
		return nil, fmt.Errorf("opening store at %s: %w", path, sanitizeError(err))
	}
	// Apply permissions after creation so a restrictive umask cannot remove
	// owner access needed for subsequent writes and index reopening.
	if err := os.Chmod(store.objects, directoryMode); err != nil {
		return nil, fmt.Errorf("opening store at %s: %w", path, sanitizeError(err))
	}
	keys, err := bbolt.Open(filepath.Join(path, indexFilename), fileMode, &bbolt.Options{Timeout: wait})
	if err != nil {
		return nil, fmt.Errorf("opening storage index at %s: %w", path, sanitizeError(err))
	}
	if err := os.Chmod(filepath.Join(path, indexFilename), fileMode); err != nil {
		keys.Close()
		return nil, fmt.Errorf("opening storage index at %s: %w", path, sanitizeError(err))
	}
	if err := keys.Update(func(tx *bbolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists(keysBucket)
		return err
	}); err != nil {
		keys.Close()
		return nil, fmt.Errorf("opening storage index at %s: %w", path, sanitizeError(err))
	}
	store.keys = keys
	if err := store.removeTemporaryFiles(); err != nil {
		keys.Close()
		return nil, fmt.Errorf("cleaning interrupted storage uploads: %w", sanitizeError(err))
	}
	return store, nil
}

// prepareDirectory creates the object directory of a new store. It refuses a
// store restored without its index or without its objects: file names alone
// cannot give the keys back.
func (s *Store) prepareDirectory() error {
	index, err := os.Stat(filepath.Join(s.directory, indexFilename))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	indexed := err == nil && index.Size() > 0
	objects, err := os.Open(s.objects)
	if errors.Is(err, fs.ErrNotExist) && !indexed {
		return os.Mkdir(s.objects, directoryMode)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("listing.db has no files directory beside it")
	}
	if err != nil {
		return err
	}
	defer objects.Close()
	if indexed {
		return nil
	}
	if _, err := objects.Readdirnames(1); err == nil {
		return errors.New("the files directory has objects but no listing.db beside it")
	} else if !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// Close closes the key index and releases its process lock.
func (s *Store) Close() error {
	return sanitizeError(s.keys.Close())
}

// CheckHealth checks the root, object directory, and index without exposing
// filesystem paths on the public health endpoint.
func (s *Store) CheckHealth(context.Context) error {
	if err := s.checkFolder(); err != nil {
		return fmt.Errorf("the store: %w", err)
	}
	// The root alone can survive loss of the object directory or index access.
	if info, err := os.Stat(s.objects); err != nil {
		return fmt.Errorf("the store: %w", sanitizeError(err))
	} else if !info.IsDir() {
		return errors.New("store: object directory was replaced by a file")
	}
	if err := s.keys.View(func(*bbolt.Tx) error { return nil }); err != nil {
		return fmt.Errorf("store: %w", sanitizedError{message: "cannot read key index", cause: err})
	}
	return nil
}

// checkFolder verifies that the configured storage directory still exists.
func (s *Store) checkFolder() error {
	info, err := os.Stat(s.directory)
	if err != nil {
		return sanitizeError(err)
	}
	if !info.IsDir() {
		return errors.New("storage path must be a directory, got a file")
	}
	return nil
}

// Put durably replaces a key with size bytes and records it in the index.
// Short input leaves the existing key unchanged; excess input is ignored.
// Size -1 streams until EOF.
func (s *Store) Put(_ context.Context, key string, content io.Reader, size int64) error {
	temporary, err := os.CreateTemp(s.objects, ".upload-")
	if err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	// Remove an unpublished temporary file on any return path.
	defer os.Remove(temporary.Name())
	defer temporary.Close()

	if size == -1 {
		_, err = io.Copy(temporary, content)
	} else {
		_, err = io.CopyN(temporary, content, size)
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	if err := temporary.Chmod(fileMode); err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	// Sync data before publication, then publish before indexing. A crash may
	// leave unlisted data but must not index an incompletely written file.
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	if err := s.placeFile(key, temporary.Name()); err != nil {
		return fmt.Errorf("writing %s: %w", key, sanitizeError(err))
	}
	return nil
}

// placeFile serializes file publication and its index update against deletion.
func (s *Store) placeFile(key, from string) error {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	// Check whether the key is indexed before publishing the replacement.
	// Cleanup must never infer absence from a failed post-publication lookup,
	// which could delete a replacement for an existing object.
	wasIndexed, err := s.hasKey(key)
	if err != nil {
		return err
	}
	// Use that result even if later index reads become unavailable.
	if err := os.Rename(from, s.pathOf(key)); err != nil {
		return err
	}
	if err := s.recordKey(key); err != nil {
		// Rename already replaced the old file; it cannot be restored here.
		// Try to remove objects whose keys were not already indexed, avoiding
		// unlisted readable data. Previously indexed keys retain the new bytes.
		if !wasIndexed {
			os.Remove(s.pathOf(key))
		}
		return err
	}
	return nil
}

// recordKey persists the directory entry before committing the key index.
func (s *Store) recordKey(key string) error {
	if err := s.syncFolder(); err != nil {
		return err
	}
	return s.putKey(key)
}

// syncFolder persists renames and unlinks. Syncing file contents does not persist
// directory entries; the flat object layout requires only this one directory sync.
func (s *Store) syncFolder() error {
	folder, err := os.Open(s.objects)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

// Get opens the hashed filename directly and returns its size. The caller must
// close the reader. Absent objects return an error matching fs.ErrNotExist.
func (s *Store) Get(_ context.Context, key string) (io.ReadCloser, int64, error) {
	// A modified store directory may contain a FIFO or symlink. Nonblocking
	// open avoids waiting on a FIFO; no-follow prevents reading a symlink target
	// that was never stored here.
	file, err := os.OpenFile(s.pathOf(key), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, syscall.ELOOP) {
		// Symlink targets do not count as stored objects.
		return nil, 0, fmt.Errorf("reading %s: %w", key, fs.ErrNotExist)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("reading %s: %w", key, sanitizeError(err))
	}
	// Stat the open descriptor so a concurrent rename cannot pair old content
	// with the replacement file's size.
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, fmt.Errorf("reading %s: %w", key, sanitizeError(err))
	}
	// Only regular files represent objects.
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, 0, fmt.Errorf("reading %s: %w", key, fs.ErrNotExist)
	}
	return hidingReader{file}, info.Size(), nil
}

// hidingReader removes filesystem paths from errors returned after Get succeeds.
type hidingReader struct{ io.ReadCloser }

func (s hidingReader) Read(buffer []byte) (int, error) {
	read, err := s.ReadCloser.Read(buffer)
	return read, sanitizeError(err)
}

func (s hidingReader) Close() error { return sanitizeError(s.ReadCloser.Close()) }

// Delete removes data before its index entry and succeeds for absent objects.
// A crash may leave a stale listing, repairable by retry, but must not leave
// unlisted readable data that the hashed filename cannot identify.
func (s *Store) Delete(_ context.Context, key string) error {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	if err := os.Remove(s.pathOf(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("deleting %s: %w", key, sanitizeError(err))
	}
	// Persist the unlink before Bolt's durable commit; otherwise power loss
	// could restore the file after its index entry was permanently removed.
	if err := s.syncFolder(); err != nil {
		return fmt.Errorf("deleting %s: %w", key, sanitizeError(err))
	}
	if err := s.removeKey(key); err != nil {
		// Data is already gone; the remaining stale entry is removed by a retry.
		return fmt.Errorf("deleting %s: %w", key, err)
	}
	return nil
}

// Keys returns the requested key and slash-delimited descendants, sorted.
// Two seeks avoid scanning unrelated names: prefix+"-" sorts between prefix
// and prefix+"/", so the matching objects are not one contiguous prefix range.
func (s *Store) Keys(_ context.Context, prefix string) ([]string, error) {
	found := []string{}
	err := s.keys.View(func(tx *bbolt.Tx) error {
		cursor := tx.Bucket(keysBucket).Cursor()
		if key, _ := cursor.Seek([]byte(prefix)); string(key) == prefix {
			found = append(found, prefix)
		}
		descendantPrefix := prefix + "/"
		for key, _ := cursor.Seek([]byte(descendantPrefix)); key != nil; key, _ = cursor.Next() {
			if !strings.HasPrefix(string(key), descendantPrefix) {
				return nil
			}
			found = append(found, string(key))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing prefix %s: %w", prefix, sanitizedError{message: "cannot read key index", cause: err})
	}
	return found, nil
}

// pathOf hashes a key into a fixed-length filename within the object directory.
// Untrusted key text never becomes part of the filesystem path.
func (s *Store) pathOf(key string) string {
	digest := sha256.Sum256([]byte(key))
	// Retain the full digest to avoid introducing a truncated-hash collision budget.
	return filepath.Join(s.objects, hex.EncodeToString(digest[:]))
}

// sanitizedError hides Bolt errors that embed filesystem paths in plain text,
// such as "file resize error: %s". It preserves errors.Is checks without Unwrap,
// which would allow callers to recover and print the original sensitive message.
type sanitizedError struct {
	message string
	cause   error
}

func (s sanitizedError) Error() string { return s.message }

func (s sanitizedError) Is(target error) bool { return errors.Is(s.cause, target) }

// putKey inserts an index entry and sanitizes any Bolt error.
func (s *Store) putKey(key string) error {
	if err := s.keys.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(keysBucket).Put([]byte(key), nil)
	}); err != nil {
		return sanitizedError{message: "cannot update key index", cause: err}
	}
	return nil
}

// removeKey deletes an index entry.
func (s *Store) removeKey(key string) error {
	if err := s.keys.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(keysBucket).Delete([]byte(key))
	}); err != nil {
		return sanitizedError{message: "cannot update key index", cause: err}
	}
	return nil
}

// hasKey distinguishes absence from an index failure. Publication cleanup uses
// the result to decide whether removing a file would destroy an existing object.
func (s *Store) hasKey(key string) (bool, error) {
	exists := false
	if err := s.keys.View(func(tx *bbolt.Tx) error {
		// Index values are empty; use cursor equality rather than value presence.
		found, _ := tx.Bucket(keysBucket).Cursor().Seek([]byte(key))
		exists = string(found) == key
		return nil
	}); err != nil {
		return false, sanitizedError{message: "cannot read key index", cause: err}
	}
	return exists, nil
}

// sanitizeError removes path-bearing wrappers while preserving the underlying
// cause for errors.Is, including fs.ErrNotExist.
func sanitizeError(err error) error {
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Err
	}
	var linkError *os.LinkError
	if errors.As(err, &linkError) {
		return linkError.Err
	}
	return err
}
