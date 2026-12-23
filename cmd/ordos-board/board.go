package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/api"
	"code.kilantis.com/ordos-board/internal/calls"
	callStore "code.kilantis.com/ordos-board/internal/calls/store"
	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	notificationStore "code.kilantis.com/ordos-board/internal/notification/store"
	"code.kilantis.com/ordos-board/internal/oidcclient"
	"code.kilantis.com/ordos-board/internal/pages"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
	"code.kilantis.com/ordos-board/internal/settings"
	"code.kilantis.com/ordos-board/internal/storage"
	"code.kilantis.com/ordos-board/internal/tlscerts"
)

// A board is everything the server holds open: the database, the object store
// and the repositories built on them. Its Close releases what it opened, in the
// order that leaves nothing holding a lock.
type board struct {
	settings settings.Settings
	database *db.Database
	store    *storage.Store
	// tls is the zero value when https is disabled.
	tls tlscerts.Materials

	accounts      *accessStore.Store
	configuration *configurationStore.Store
	signing       *configurationStore.SigningKeys
	intents       *intentStore.Store
	proofs        *proofStore.Store
	discussion    *discussionStore.Store
	notifications *notificationStore.Store
}

// open loads startup configuration and applies schemas in dependency order:
// configuration, intents, then their proofs, discussions and notifications.
func open(ctx context.Context, directory string) (*board, error) {
	read, err := settings.Read(directory)
	if err != nil {
		return nil, err
	}
	return openSettings(ctx, directory, read)
}

func openSettings(ctx context.Context, directory string, read settings.Settings) (*board, error) {
	var err error
	opened := &board{settings: read}
	database, err := db.Open(ctx, db.Settings{
		Path:    settings.Directory(directory, read.Database.Path),
		Readers: read.Database.Readers,
		Wait:    read.Database.Wait,
	})
	if err != nil {
		return nil, err
	}
	opened.database = database

	for _, schema := range []func() (string, fs.FS, error){
		configurationStore.Schema, accessStore.Schema, intentStore.Schema,
		proofStore.Schema, discussionStore.Schema, callStore.Schema, notificationStore.Schema,
	} {
		name, files, err := schema()
		if err != nil {
			return nil, errors.Join(err, opened.Close())
		}
		if err := database.Migrate(ctx, name, files); err != nil {
			return nil, errors.Join(err, opened.Close())
		}
	}

	switch {
	case read.Store.Disk != nil:
		opened.store, err = storage.OnDisk(storage.Disk{
			Path: settings.Directory(directory, read.Store.Disk.Path),
			Wait: read.Store.Disk.Wait,
		})
	case read.Store.S3 != nil:
		opened.store, err = storage.InBucket(ctx, *read.Store.S3)
	default:
		err = fmt.Errorf("no object store is configured")
	}
	if err != nil {
		return nil, errors.Join(err, opened.Close())
	}

	files := opened.store.Files()
	opened.accounts = accessStore.New(database)
	opened.configuration = configurationStore.New(database)
	hasKeys, err := configurationStore.HasSigningKeys(ctx, database)
	if err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	keyDirectory := directory
	if read.DataDirectory != "" {
		keyDirectory = settings.Directory(directory, read.DataDirectory)
	}
	master, err := encryptionKey(keyDirectory, !hasKeys)
	if err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	if read.TLS.Enabled {
		hostname, err := apiURLHostname(read.APIURL)
		if err != nil {
			return nil, errors.Join(err, opened.Close())
		}
		materials, err := tlscerts.Load(read.TLS, keyDirectory, hostname)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("preparing HTTPS: %w", err), opened.Close())
		}
		opened.tls = materials
	}
	opened.signing, err = configurationStore.NewSigningKeys(database, master)
	if err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	if err := opened.signing.Ensure(ctx, time.Now()); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	if _, err := opened.signing.Credentials(ctx); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	opened.intents = intentStore.New(database)
	opened.proofs = proofStore.New(database, files)
	opened.discussion = discussionStore.New(database, files)
	opened.notifications = notificationStore.New(database)
	return opened, nil
}

// Close releases the object store and the database.
func (b *board) Close() error {
	var closing []error
	if b.store != nil {
		closing = append(closing, b.store.Close())
	}
	if b.database != nil {
		closing = append(closing, b.database.Close())
	}
	return errors.Join(closing...)
}

// server builds the HTTP server this board serves.
func (b *board) server(directory string, log *slog.Logger) (*api.Server, error) {
	guard, err := access.NewGuard(b.settings.APIURL)
	if err != nil {
		return nil, err
	}
	config := b.settings.OIDC
	if config != nil {
		local := *config
		local.CAFile = settings.Directory(directory, local.CAFile)
		config = &local
	}
	oidcLogin, err := oidcclient.New(config, b.settings.APIURL)
	if err != nil {
		return nil, err
	}
	options := api.Options{
		OIDC:  oidcLogin,
		Guard: guard, APIURL: b.settings.APIURL, Interface: pages.Files(),
		Accounts: b.accounts, Configuration: b.configuration, Intents: b.intents,
		Proofs: b.proofs, Discussion: b.discussion, Notifications: b.notifications,
		Deliveries:  callStore.New(b.database),
		Sender:      calls.NewStoredSender(b.signing.Credentials, b.settings.APIURL, time.Now),
		SigningKeys: b.signing,
		CA:          b.tls.CA,
		Health: []api.Component{
			{Name: "database", Check: func() error {
				ctx, stop := context.WithTimeout(context.Background(), healthWait)
				defer stop()
				return b.database.CheckHealth(ctx)
			}},
			{Name: "store", Check: func() error {
				ctx, stop := context.WithTimeout(context.Background(), healthWait)
				defer stop()
				return b.store.CheckHealth(ctx)
			}},
		},
		Log: log,
	}
	if b.settings.Interface != "" {
		built := settings.Directory(directory, b.settings.Interface)
		if _, err := os.Stat(built); err != nil {
			return nil, fmt.Errorf("the built interface at %s: %w", built, err)
		}
		options.Interface = os.DirFS(built)
	}
	return api.New(options)
}

// healthWait bounds a health check. A component that has not answered by then
// is not answering as far as a monitor is concerned.
const healthWait = 3 * time.Second

// apiURLHostname returns the host a generated certificate must cover: the one
// clients use to reach this board, per api-url.
func apiURLHostname(apiURL string) (string, error) {
	parsed, err := url.Parse(apiURL)
	if err != nil {
		return "", fmt.Errorf("api-url %q: %w", apiURL, err)
	}
	return parsed.Hostname(), nil
}
