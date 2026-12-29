# Karsis Vault

A constant-time crypto toolkit in pure Karsis (`.krs`): SHA-256, HMAC-SHA-256,
PBKDF2-HMAC-SHA-256 and HKDF-SHA-256. No heap, no recursion, and every key or
password byte is `secret`-qualified.

Build and run:

    karsisc -mode=app -hardened-checks=on -o bin/karsis_vault .
    ./bin/karsis_vault

It checks itself against the FIPS 180-4, RFC 4231 and RFC 5869 vectors, plus
PBKDF2 vectors. Extra tests cover SHA-256 padding boundaries and a 1,000,000-byte
streamed hash. Exit code 0 means every vector passed.

Layout: `sha256/` (streaming core), `hmac/`, `kdf/` (PBKDF2 and HKDF),
`vault/` (the only place secrets are promoted or declassified), `main.krs`.
