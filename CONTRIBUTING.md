# Contributing to updraft

You need Go 1.27, `make` and a unix system. `make bits` also needs `node`.

## What a change needs

A pull request is complete: it includes the tests for what it changes, and CI passes. A few things have to be kept:

- **An equation has a source or says that it is ours.** The pages of equations, [power](docs/math/power.md),
  [limits](docs/math/limits.md), [heat](docs/math/inside.md), [rooms](docs/math/room.md) and [loops](docs/math/loop.md), have its
  units, its range, what speaks against it, and the name of its function. Cite what you have read, and never add the paper itself.
  Its test has a value that was worked out by hand or by others, and not by the code.
- **An invented number is called invented**, and what nobody has shown is in [the stand-ins](docs/stand-ins.md).
- **The same bits everywhere.** Write each product of floats as `float64(x * y)`, and take `Exp`, `Log` and `Pow` from
  `internal/num`. A test finds what does not. It does not look at tests, where the same holds for inputs of a run that is hashed.
- **A step has a length**, in seconds, as an argument. Nothing counts steps where it means seconds.
- **No clock, file, network or goroutine** in the packages of the model, which is all but `device`, `plant/fromroost`,
  `scenario` and `internal`, and nothing that they are given is changed. `device` has none of them either.
- **Layers.** `layers_test.go` holds what each package may import. A new package gets its place there first. The packages of the
  model import the standard library and each other alone. Only `device` and what is above it may import
  [roost](https://github.com/sineferro/roost). Nothing here imports a program that has updraft inside.
- **A device, not a server.** Package `inside` is for whatever has parts, fans, pumps and supplies.
- **Real data stays out.** Say of a value where it is, its kind and its length, never the value.
- **Form.** Plain ASCII, lines of at most 130 columns, and every `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.

## Checks

```
make check          # all that CI runs but the tests on arm64 and of the image
make test-image     # the image: needs docker or nerdctl
```

`make reference` writes [docs/reference](docs/reference) and what the examples print anew, from the comments and the program. If
a change moves those numbers, say in it why. `make help` lists all targets. The job `ci` of the workflow is the one that has to
pass.

The workflow `integration` builds the latest releases of tyto and parliament on the updraft at hand and is not required, as a
change may break one of them on purpose. `scripts/check-tyto.sh DIR` and `scripts/check-parliament.sh DIR` do the same with a
checkout of yours, and need `jq`.

## Releases

Go fetches a module by its tag, and Go's module proxy keeps what it has fetched for good. So a pushed tag is the release, and
nothing can take it back.

1. Wait until the workflow `ci` has passed on `main`.
2. Tag that commit, and push that one tag by its name: `git push origin refs/tags/vX.Y.Z`. Never use `git push --tags`, which
   publishes every tag that you have.
3. `release.yml` makes a draft with the program for each system, an SBOM of each and their checksums, and tries the image.
   Publish the draft by hand.
4. Publishing it starts `container.yml`, which pushes the image to `ghcr.io` and moves `latest` to the latest release. It can be
   run by hand for a release that is published.

Never move or delete a tag. If a release is bad, name it in a `retract` line of `go.mod`, and make the next release.

## Commits

Commit messages say what changed and why, without pointing at an outside document, ticket or planning note.
