# TI-99/4A Software Organizer

Turn a folder of TI-99/4A downloads into an organized library. `ti99-organizer` recognizes 48,869 items by content, so even a file named `001.dsk` can get a meaningful title.

It keeps cartridge pairs and multi-disk sets together, extracts BASIC, Extended BASIC and likely standalone Editor/Assembler option 5 programs, and writes a searchable `Catalog.csv`. Identical disk images are combined by default. The source files stay untouched.

## Install

[Download for macOS, Linux or Windows](https://github.com/Distortions81/ti99-organizer/releases/latest) and unpack the archive. Run `./ti99-organizer` from that folder in a terminal, or `.\ti99-organizer.exe` in PowerShell.

Or install with Go 1.25 or newer.

```sh
go install github.com/Distortions81/ti99-organizer@latest
```

## Organize your collection

```sh
ti99-organizer "./Downloads" "./Library"
```

The first argument can be a folder, ZIP, single file or direct download URL. Choose a fresh destination outside the source folder. Omit the destination to use the current directory.

Add `-dry-run` before the source to preview file counts. Run `ti99-organizer -h` for all options.

## Folder layout

Small categories stay flat. Larger ones use subjects such as `BASIC/Arcade/Maze & Chase` and `DISKS/Utilities/Copy & Backup`. The catalog includes 301 subject folders from the reference collection. For unknown titles, the organizer checks the title, program prompts, BASIC calls, volume label and disk directory as applicable. If a subject still exceeds the selected size, numbered collections hold the overflow. Content classification is approximate.

| Option | Behavior |
| --- | --- |
| `-preset encore` | Default. Target 500 entries per folder. |
| `-preset general` | Target 12,000 entries per folder. |
| `-limit 250` | Override the preset. The minimum is 4. |
| `-tapedeck library.json` | Use a local TapeDeck99 library for additional hints. No network access is needed for the metadata. |
| `-ea5=false` | Skip E/A 5 extraction and loose E/A 5 imports. |
| `-extract=false` | Skip program extraction from disk images. |
| `-csv=false` | Omit the CSV unless cleanup is enabled. |

The limits apply to software entries. Both files of a cartridge pair count toward the limit. A multipart E/A 5 program occupies one folder. Named sets always stay together, and the limit does not count navigation folders. TapeDeck99 matches use unambiguous title aliases. Descriptions can help classify a program but never decide whether it is a duplicate.

## Review redundant disks

Run a preview and then export to a fresh directory.

```sh
ti99-organizer -dry-run -cleanup ./Downloads ./Library
ti99-organizer -cleanup ./Downloads ./Library
```

With `-cleanup`, the organizer can leave two types of disk out of the **output**.

* A second image with the same volume information, allocation map and every allocated sector identical.
* An image containing only short BASIC or Extended BASIC programs, with every file byte-for-byte present in the output and no recognized file, loader or external-code dependency.

Named sets, invalid allocation maps, empty directories and suspected raw-sector users are excluded from this extra cleanup. Matching filenames and file contents alone are reported for review. An image containing assembly programs or data files stays available unless it duplicates another image. The checks are conservative heuristics. Programs can construct filenames or read raw sectors dynamically. Keep your originals.

Filter `Catalog.csv` by format, subject or decision. Each source occurrence has its own row, so several rows can point to one output. The report includes original filenames, source images and internal TI filenames. An omitted disk has a blank output path. Cleanup always writes the report. A dry run writes nothing.

## Editor/Assembler option 5

Each candidate goes into `EA5/<category>/<title>/`. A multipart program has numbered TIFILES PROGRAM files with the original internal TI names. Start with the first file. The organizer follows continuation chains, checks load bounds and fingerprints the ordered segments together. It also reads loose TIFILES chains in the same source directory. Screening checks for common loader and disk dependencies. Extraction does not verify gameplay. The current Encore browser still launches E/A 5 from mounted disks.

The organizer reads standard 90, 180 and 360 KiB TI sector images. Large banked CPU images must start with the TI cartridge marker and have a power-of-two size up to 4 MiB. This is a software library export. Preserve the original card for settings, system files and specialized volumes such as Encore's 8 MiB disk.

## Example results

Here's part of an organized library with one cartridge folder expanded.

```text
Library/
├── BASIC/
├── CARTS/
│   ├── Adventure & RPG/
│   │   ├── Adventure.G
│   │   ├── Fantasy.C
│   │   ├── Fantasy.G
│   │   ├── Hunt the Wumpus.G
│   │   ├── King of the Castle.C
│   │   ├── Return to Pirate's Isle.C
│   │   ├── Return to Pirate's Isle.G
│   │   ├── The Castle.C
│   │   ├── Treasure Island.C
│   │   ├── Treasure Island.G
│   │   └── Tunnels of Doom.G
│   ├── Arcade/
│   ├── Business & Finance/
│   ├── Education/
│   ├── Graphics & Demos/
│   ├── Music & Sound/
│   ├── Other/
│   ├── Programming/
│   ├── Puzzle & Strategy/
│   ├── Space/
│   └── Utilities/
├── DISKS/
├── EA5/
├── XBASIC/
└── Catalog.csv
```

<details>
<summary>See how the organizer renames files and skips duplicates</summary>

| In `Downloads/` | In `Library/` |
| --- | --- |
| `game.bas` and its duplicate `copy.bas` | `BASIC/Puzzle & Strategy/Hangman.BAS` |
| `romC.bin` | `CARTS/Space/Parsec.C` |
| `romG.bin` | `CARTS/Space/Parsec.G` |
| `001.dsk` | `DISKS/Puzzle & Strategy/Yahtzee.DSK` |

The organizer also extracted two Extended BASIC programs from the Yahtzee disk and kept the disk image intact.

```text
XBASIC/Graphics & Demos/Rotate.XB
XBASIC/Puzzle & Strategy/Yahtxb.XB
```

</details>

## Rebuilding the identification catalog

`ti99-organizer -build-catalog ./Library titles.new.tsv` reads a cleaned directory or ZIP. Each row contains a content fingerprint, format, category, set name and title, with an optional sixth subject field. Keep the file sorted by fingerprint. The bundled catalog contains metadata only. The output of this command is for reviewing and rebuilding the embedded database.

[MIT License](LICENSE)
