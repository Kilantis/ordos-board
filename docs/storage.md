# Storage

SQLite holds configuration, accounts, intents, reports, discussions, reading
markers and file references. An S3-compatible bucket holds proof documents and
attachment bytes. The bucket must already exist; dedicate it to one board.

## SQLite

The database uses one writer, a separate read pool, WAL and full synchronous
writes. Transactions enforce constraints such as valid intent states, unique
IDs and session revocation with account changes.

Domains embed SQL migrations. Startup applies them in dependency order:
configuration, access, intent, proof, discussion, webhook deliveries and notifications. The migration ledger checks
filenames, order and hashes. Never edit an applied file, including its comments;
add a later migration. Migration SQL must not manage its own transactions.

## Objects

`storage.Files` provides reads, writes, deletes and listing. Any S3-compatible
service works. The [Docker example](distribution.md#test-with-docker) includes one
that keeps each object as a file in a local directory. The tests use a local HTTP
fixture; test compatibility with your provider before deployment.

Keys are server-generated storage addresses, separate from uploaded filenames.
Domains upload content before committing the reference in SQLite. If the SQL
write fails, they attempt to delete the uploaded object. A failed cleanup or an
interrupted operation can leave an unreferenced object.

Deletion removes metadata before object content. Deleting an intent cascades its
proof rows; the current implementation does not collect the corresponding proof
objects. There is no general garbage collector.

## Backup

Back up the database, the objects and the keys before an upgrade.

Stop the server for a consistent backup. Preserve the SQLite files, the objects
in the bucket, `config.yaml` and `secrets.yaml`. Keep the generated `data-directory/tls/` directory private and
include it in the backup so clients can continue trusting the same CA.
Back up `data-directory/.encryption-key` securely as well.
The database cannot decrypt its credentials without that key. Restore them together and verify startup and document downloads.
A database-only backup cannot restore proofs or attachments. ordos-board provides no
online backup command.
