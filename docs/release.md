# Release process

## Versioning and layout

- The current source tree is v2. The Go module remains
  `github.com/petealeon/tbible/v2`.
- v1 is preserved in `legacy/v1/` and on the `v1` branch with tag `v1.0.0`.
- Application releases use tags `vX.Y.Z`. The v2.3 line is tagged `v2.3.0`.
- Translation packs are versioned independently, one release tag per index
  format. The current tag is `packs-v2`; `packs-v1` stays published for older
  clients that cannot read a v2 index. Pack IDs and URLs are recorded in the
  committed catalog.

## Before a release

1. Update `Makefile VERSION`, `scripts/dist.sh`, `install.sh`,
   `scripts/install.ps1`, `internal/version.Version`, CI, and the README.
2. Refresh screenshots if the layout changed.
3. Run the full checks:

   ```sh
   gofmt -l .
   go vet ./...
   go test ./...
   go build ./...
   go run ./cmd/tbgen --verify
   ```

4. If source data changed, regenerate and verify the embedded artefacts and
   packs:

   ```sh
   make gen
   make verify
   make packs
   ```

   The generated catalog is committed. Its hashes must match the `.tbp` files.

## Building assets

```sh
make dist VERSION=2.3.0
cd dist
sha256sum -c tbible-2.3.0-checksums.txt
```

`scripts/dist.sh` produces:

- one standard archive per OS/architecture with only the executable;
- one `*-offline.tar.gz` or `*-offline.zip` per platform containing the
  executable, catalog, and all four translation packs;
- the standalone `.tbp` files and `catalog.json` for the `packs-v2` release;
- `tbible-2.3.0-checksums.txt` covering every asset.

All release builds set `CGO_ENABLED=0`, use `-trimpath`, and inject the version
with `-ldflags`.

The CLI updater normalises `TBIBLE_API_BASE` and `TBIBLE_RELEASE_BASE` for local
mirrors and smoke tests. Production builds leave both unset and use GitHub.

## Publishing

Publish the application release first so installer URLs resolve:

```sh
gh release create v2.3.0 \
  dist/tbible-2.3.0-* \
  dist/tbible-2.3.0-checksums.txt \
  --title "tbible 2.3.0" \
  --notes-file RELEASE_NOTES.md
```

Then publish the pack release using the exact catalog URLs. Use a new tag only
when the pack or index format changes; otherwise upload the rebuilt packs to the
existing tag with `gh release upload <tag> ... --clobber`.

```sh
gh release create packs-v2 \
  dist/packs/asv.tbp dist/packs/web.tbp dist/packs/ylt.tbp dist/packs/wmb.tbp \
  dist/packs/catalog.json \
  --title "tbible translation packs v2" \
  --notes "Data-only public-domain translation packs. Hashes are in catalog.json."
```

Verify that each catalog `url` returns the file whose SHA-256 matches its
`sha256` field. The installers download only the standard binary archive; the
offline bundles are manual downloads described in the README.

## Post-release

- Confirm the CI checksum job passes for the tagged version.
- Confirm `--list-translations` works from a clean install.
- Confirm `tbible --check-update` reports the new version as current.
- Confirm a fresh profile can install one pack, set it primary, and add a
  parallel view.
- Confirm `--ephemeral` refuses downloads and writes no state file.
- Do not add network workarounds to user docs. Restricted environments should
  use the offline bundle.
