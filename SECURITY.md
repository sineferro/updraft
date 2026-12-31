# Security

## Reporting

Report a vulnerability privately, through GitHub's private vulnerability reporting: "Report a vulnerability" on the
repository's Security tab. Please do not open a public issue for one.

## Supported versions

Only the latest release is supported. A fix goes into the next release.

## Scope

updraft works out the power and heat of a plant that a file describes. It opens no network connection, needs no login, and
runs with the rights of whoever starts it.

These are vulnerabilities:

- A plant or scenario file that has the program or its packages write a file, start a program or open a connection.
- A plant or scenario file of ordinary size that keeps the program from ever ending, or exhausts its memory.

A wrong temperature, or a breaker that opens at the wrong time, is a fault but no vulnerability: please open an issue. And no
one should decide by updraft whether a real room is safe. [Stand-ins](docs/stand-ins.md) says what it assumes.
