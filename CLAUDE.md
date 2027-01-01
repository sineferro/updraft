# updraft

Updraft models power and heat, from the inside of one device to a room. Module `github.com/sineferro/updraft`, Go 1.27, unix
only. Windows is out of scope and settled: no code paths, shims, CI, install notes or review findings.

[CONTRIBUTING.md](CONTRIBUTING.md) has the rules, and [docs/math](docs/math) the equations. Read both before
changing the model. Rules for this machine alone, if any, are in `CLAUDE.local.md` (git-ignored).

- Never cite from memory. Open the source, and name the page, table or figure.
- What a program embeds is thin on its side: every equation, number and curve is here, and none is there.
- Tight code: no slop, no API without a caller, no knob nothing sets. The model takes the standard library and itself alone.
  Only `device` and what is above it may import [roost](https://github.com/sineferro/roost).
- Comments are rare and say why. Doc comments state the contract of an exported item.
- Every behaviour has a test that fails when it breaks, and that does not pass on a stub's zero values.
- If a hash in `TestTheSameBitsEverywhere` or in a sweep changes, know why before you change the constant. Run `make bits` after.
- Judge a check by its exit code. `make check` is all that CI runs but the tests on arm64 and of the
  image, which is `make test-image`.
- The repository is self-contained: no private documents, decision numbers, planning phases or PR numbers in code or commits.
- Agents push or change a remote only when the user asks.
