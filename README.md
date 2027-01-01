# ordos-board

> **In development.** Commands, APIs, configuration and data formats can change without notice.

ordos-board tracks work for one project. Describe work as intents, move them
through states you configure, and discuss them in comments and topics.
Automated clients can submit proofs and report workflow runs.

One Go process serves the web interface and API, with state in SQLite and files
in an S3 bucket. Use it on its own or connect it to
[ordos](https://github.com/Kilantis/ordos) to run workflows for your intents.

## Try it

Follow the [Quickstart](docs/quickstart.md) to build from source, start a local
board and create your first intent. You will need Go, Node.js with npm, Git
and Python 3; the guide gives the required versions and commands.

## Documentation

- [Overview](docs/overview.md) — concepts and features.
- [Configure your process](docs/process.md) — states and transitions.
- [Connect ordos](docs/ordos.md) or integrate through the [API](docs/api.md).
- [Run a board for a team](docs/production.md) and [secure it](docs/security.md).
- [Documentation index](docs/README.md) — all guides and references.

## Contribute

Read [Contributing](CONTRIBUTING.md) for the CLA and contribution process, and
[Development](docs/development.md) for builds and tests. Shared interface
components live in [Sienna](https://github.com/Kilantis/sienna).

## License

[Apache License 2.0](LICENSE). See [Licensing](docs/licensing.md) for
redistribution and third-party notices.
