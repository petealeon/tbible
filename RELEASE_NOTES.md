# tbible 2.4.0

This release strengthens Strong's. The dictionary now docks beside the text
instead of replacing the screen, numbers can be searched directly, and every
entry reports where it occurs. Corpus, pack, index, and state formats are
unchanged.

- `d` opens **Strong's Pane** (`K` remains an alias): beside the text when the
  terminal is wide enough, below it when it is not, and never as a full-screen
  overlay. The highlighted word stays visible in a context line while you keep
  reading with `j`/`k`, `w`/`W`, and the normal navigation keys.
- The pane shows the entry's lemma, transliteration, gloss, occurrence total,
  verse count, Old and New Testament split, top books, first occurrence, and the
  translation the tags came from. `a` lists every tagged verse and `H` opens the
  existing heatmap for that number.
- The omnibox accepts `H7225` and `G3056` (any case) as Strong's lookups. An
  exact number answers with its tagged verses, each row naming the word that
  number refers to, with a compact entry banner above the list. `a` from the
  pane lands on that same verse list, starting at the first verse.
  `strongs:love` searches the lexicon by gloss, lemma, or transliteration. A
  bare `7225` remains a chapter or verse reference.
- Tag results respect the scope chip, and their complete match set feeds the
  inline and full heatmaps without a word-index rerun.
- The status line, screen footers, preview, and pane share one wording:
  `d/K Strong's Pane`, `w/W Word`, `a All Verses`, `H Heatmap`, `Esc Close`.
  The reader sidebar no longer repeats truncated hints.
- Help, the command palette, and the README document the keys and syntax.

# tbible 2.3.0

This release is about speed. Startup, search, cursor movement, and scrolling all
do less work; the corpus, pack container, state file, and TUI layout are
unchanged.

- Launch time drops from roughly 380 ms to 32 ms, and resident memory from about
  100 MB to 47 MB, by opening the corpus, index, Strong's lexicon, and parallel
  translations away from the first frame, and by handing decoded buffers back
  once they are no longer needed.
- A quoted phrase is answered from token positions instead of re-reading and
  tokenising candidate verses: `"the lord"` falls from 49 ms to 1.4 ms on the
  KJV, and phrase queries in downloaded translations get about 3x faster.
- The search screen ranks only the rows it displays and reuses rendered rows,
  the preview, the help text, and the heatmap across keystrokes.
- The reader caches its laid-out chapter per verse, so moving the cursor no
  longer re-wraps and re-styles the whole chapter.
- The index format is now version 2, which adds token positions. Existing packs
  keep working: a version 1 index is still read, and its phrase queries are
  verified against verse text instead.
- A pack that exists but cannot be opened now reports why, instead of claiming
  the translation is not installed.

# tbible 2.2.1

This patch makes the translations picker responsive. The corpus, Strong's data,
pack catalog, on-disk state, and TUI layout are unchanged.

- Listing translations now reads only each pack's manifest instead of decoding
  and hashing its full corpus and index.
- Translation names are cached, so navigating the picker does not reopen pack
  files on every frame.
- Selecting primary or parallel translations reuses already-loaded views and
  defers the search-view rebuild until the picker closes.
- No network, telemetry, state, or pack-format behaviour changed. Existing
  packs continue to work without regeneration.

# tbible 2.2.0

This release adds an explicit CLI updater. The corpus, Strong's data, pack
catalog, on-disk state, and TUI are unchanged.

- `tbible --check-update` reports whether a newer GitHub release is available.
- `tbible --update`, also available as `tbible -u`, downloads the correct
  release asset for the current OS and architecture, verifies its SHA-256
  checksum, and replaces the installed executable.
- Updates do not touch notes, bookmarks, settings, catalog data, or translation
  packs. There is still no startup network access, background check, or
  telemetry.
- Windows stages the new executable and swaps it in after the current process
  exits; restart `tbible` to use the update.
- Both update commands are refused in ephemeral mode. Restricted machines
  should continue to use the offline bundles.

# tbible 2.1.2

This patch clarifies how Strong's tags work in downloadable translations. No
data format, pack, or catalog changed.

- README, help, and the command palette now say Strong's tags are
  corpus-supplied instead of describing them as KJV-only.
- Corrected the offline-bundle download examples to use the current release's
  asset filenames.
- ASV, WEB, and WMB really do include Strong's spans from their eBible USFM
  sources. Those tags are reproduced as supplied and may be approximate; the
  embedded KJV remains the curated set recommended for word studies.
- Pack generation now fails if a source expected to carry Strong's spans
  produces a pack without them, and reports the span count for every pack.

# tbible 2.1.1

This patch improves Strong's presentation and keyboard selection. It does not
change the corpus, pack catalog, or on-disk state, so v2.1.0 users can upgrade
in place.

- Inline Strong's numbers now appear immediately after the word or phrase they
  annotate, including when decoration styles or line wraps split a verse.
- `s` focuses the first tagged word in the current verse. `w` and `W` move that
  word cursor without moving the verse cursor.
- `K` opens the dictionary entry for the highlighted word. The full-screen
  overlay starts at that word, and its `j`/`k` navigation keeps the inline
  highlight in step.
- The reader sidebar, search preview, footer hints, help, and command palette
  follow the focused word instead of always using the first tag.

# tbible 2.1.0

v2.1 adds translation, Strong's, and passage-selection features while keeping
the single-binary, offline-first design.

## New features

- **Passage selection:** press `V`, move with the normal reader keys, press `V`
  again, then copy, bookmark, or annotate the whole range. Cross-chapter ranges
  are supported. The note editor keeps the selected passage visible while you
  write.
- **Strong's numbers:** press `s` in the reader or search preview to toggle
  inline tags. Press `K` on a tag to open its STEPBible dictionary entry in a
  side summary or full-screen overlay.
- **Downloadable translations:** ASV, WEB, YLT, and WMB are available as
  data-only `.tbp` packs. Press `T` to set a primary translation, add up to
  three parallel views, install or remove packs, or explicitly refresh the
  embedded catalog. Every visible translation is labelled.
- **Offline bundles:** each platform has an archive that includes the binary,
  catalog, and all four packs.
- **Heatmap everywhere:** `Ctrl-H` or `F2` opens the result heatmap even while
  typing in the omnibox.
- **Quick hide and ephemeral mode:** `Ctrl-X` blanks the screen instantly;
  `--ephemeral` or `TBIBLE_EPHEMERAL=1` keeps all user state in memory.

## Safety and privacy

There is no telemetry, no startup network access, and no background updates.
Downloads and catalog refreshes happen only on explicit user action and are
refused in ephemeral mode. Packs are verified with a catalog SHA-256 and
internal section hashes before atomic installation.

## KJV and data integrity

The KJV corpus format was updated to carry Strong's spans. The generator reports
348,884 tags across 31,099 verses and 19,570 lexicon headwords, with no missing
entries. The canonical counts remain 66 books, 1,189 chapters, and 31,102
verses.

Attribution for Scripture and lexicon sources is in `NOTICE.md`. Architecture,
standards, data sources, privacy, and release details are in `docs/`.

## Upgrading

No state migration is required. v2.0 settings continue to work; new settings
for translation, parallel views, and Strong's are additive. Existing `.tbp`
packs are not installed automatically.
