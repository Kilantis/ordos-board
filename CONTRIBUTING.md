# Contributing to ordos-board

ordos-board is licensed under the [Apache License 2.0](LICENSE). Submit only
material you are entitled to contribute and retain third-party license and
attribution notices.

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md). Report
security problems privately, as [SECURITY.md](SECURITY.md) explains.

## Sign the Contributor License Agreement

A pull request can be merged only after each of its authors is covered by the
[Contributor License Agreement](CLA.md). Sign it once at
[cla.kilantis.com](https://cla.kilantis.com) with your GitHub account: the
signature covers your present and future contributions. The CLA check on your
pull request says when one is missing. Authors are identified by the GitHub
accounts linked to their commits' e-mail addresses.

If you contribute as part of your job, your employer may own your work. Have
your employer sign the
[Corporate Contributor License Agreement](CLA-corporate.md) listing your GitHub
account, or make sure you have its permission, before contributing.

## Prepare a change

Read the [development guide](docs/development.md) and the
conventions relevant to your change. The Go module is at the root; the interface
is in `ui/`. ordos-board talks to ordos through public APIs only. Shared
components come from [Sienna](https://github.com/Kilantis/sienna):
`design-system/` is a copy of it, so propose changes to those files in Sienna.

For a bug, describe the triggering input, expected result and observed behavior.
For a behavior or API change, explain who uses it and how existing callers or
stored data are affected. Keep unrelated changes separate.

Never include credentials, private installation data, customer material or
generated build bundles. Examples must work with disposable values. Write
documentation in English and update it when behavior changes.

## Validate and submit

Run the checks for the behavior you changed, as described in the
[development guide](docs/development.md). The usual ones are:

```sh
./run.sh test
./run.sh ui
```

Add a regression test that exercises each fixed bug. In the pull request, state
the problem, the resulting behavior, the checks actually run and any remaining
verification limits. Include screenshots when they help review a visible
interface change, using synthetic data.

The CLA policy applies to every pull request, including drafts. CI runs on
non-draft pull requests targeting `main` and on pushes to `main`; see
[CI](docs/ci.md). Release tags publish artifacts; creating a pull request does
not authorize a release or deployment.
