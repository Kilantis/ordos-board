# Configuration examples

Copy `config.yaml` and `secrets.yaml` into the server's working directory.
Fill required values and protect secrets with mode `0600`. Optional fields are
commented. The S3 bucket must already exist. All relative paths use the process
working directory, including when `--config` points elsewhere.

Startup creates data directories, applies migrations and initializes the first
administrator. Changing `initial-password` later does not change that account;
`recover-admin USER` explicitly reapplies it and restores administrator access.
