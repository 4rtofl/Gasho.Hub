[package]
name = "gasho_hub"
edition = "v0.13.3"
version = "0.1.0"

[dependencies]
ael = { path = ".gen/ael" }
packs = { path = ".gen/packs" }

[ael]
# Repository-relative globs excluded from production ownership. Ignored tests stay indexed for verified_by.
ignore = [
    "go/**/*_test.go",
    "tests/**",
    "scripts/*.test.ts",
    "scripts/*/*.test.ts",
    "infra/install/test/**",
]
