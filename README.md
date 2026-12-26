# TI-99/4A Software Organizer

Turn a folder of TI-99/4A downloads into an organized library of cartridges, disks, TI BASIC and Extended BASIC programs. `ti99-organizer` recognizes 48,260 items by their contents, so even a file named `001.dsk` can get a descriptive title.

The organizer removes duplicates, groups related disks and extracts BASIC programs while keeping the original disk images. You can use the library on your computer or copy it to an Encore-4A card. Supply your own software. No games or Extended BASIC interpreter are included.

## Install

With Go 1.25 or newer installed, run

```sh
go install github.com/Distortions81/ti99-organizer@latest
```

The executable includes the fingerprint database and launcher routines. You can also [build it from source](#building).

## Quick start

Run the executable in a terminal. On Windows PowerShell use `.\ti99-organizer.exe` in place of `ti99-organizer`. On Linux use `./ti99-organizer` if the executable is in your current directory.

```sh
ti99-organizer -dry-run "/path/to/TI downloads" "./Library"
ti99-organizer "/path/to/TI downloads" "./Library"
ti99-organizer "/path/to/collection.zip" "./AnotherLibrary"
```

With no destination, the output goes directly into your working directory.

```sh
mkdir Library
cd Library
ti99-organizer "../downloads"
```

A single supported file or a direct HTTP or HTTPS download link also works. For a website with many download links, save the downloads to a folder first. Use trusted sources and software you have permission to copy.

```sh
ti99-organizer -loaders "../my-loaders" "../disk-collection.zip" "./Library"
ti99-organizer -extract=false "../downloads" "./DisksAndLoosePrograms"
```

- `-dry-run` reads the source and checks for destination conflicts without creating card files. A direct download still uses a temporary file.
- `-extract=false` keeps the disks and skips additional extraction of their BASIC programs.
- `-loaders DIR` uses an existing supported Encore `XBASIC.SYS` from DIR. The organizer also looks in the source collection.

**Use a fresh destination outside the input tree.** The five main folders may already exist if empty. Existing content in them or an existing README.TXT or FAVS.TXT stops the operation. Unrelated files are left alone. The organizer reads each output file back to verify its contents.

## What gets organized

| Folder | Inputs |
| --- | --- |
| BASIC and XBASIC | Short tokenized PROGRAM images, numbered .BAS, .XB, .B99 and .X99 listings, short PROGRAMs in TIFILES wrappers and programs extracted from disks |
| CARTS | Matching .C with .G, .BIN or .ROM with .GRM, and standard or paged .RPK cartridges |
| DISKS | TI sector images of 90, 180 or 360 KiB with a DSK volume header |
| DUMPS | Reserved for cartridge dumps. Recognized raw cartridge pairs under a top-level DUMPS stay there. |

The scanner walks the source recursively and opens ZIPs inside a local directory. Unpack nested ZIPs first. Single downloads have a 4 GiB limit and the scan accepts up to 16 GiB of candidate files. Hidden entries and unrelated file types are ignored. The tool never launches a download. It checks supported layouts, but a plausible binary size alone cannot identify all raw cartridge files. Point it at TI software collections.

The bundled index identifies 48,260 known items by content. It covers 9,780 TI BASIC programs, 22,722 Extended BASIC programs, 15,372 disks and 386 cartridge sets. A paired cartridge counts once. Matches inherit names, categories and BASIC dialects from the cleaned library, including any errors in those labels. Unknown titles use filename cleanup, BASIC statements and strings, cartridge menu headers, disk volume names, disk directories and folder hints. The organizer makes the same subject folders across formats when they have content, splits crowded folders alphabetically, keeps cartridge pairs together, and groups recognized disk sets for swapping. Files with different data and the same cleaned name get numbered suffixes. The two recognized disk-launcher cartridges stay at the top of CARTS.

Matching disk bytes, matching cartridge sets and equivalent BASIC saves are deduplicated. For BASIC, a normalized line-pointer table identifies equivalent saves at different memory addresses. A loose file takes priority over an extracted copy. The organizer keeps the complete disk image since some programs depend on companion files. PC99 track images, XB long format, arbitrary cartridge hardware and malformed data are outside the supported formats. Ambiguous cartridge pairs are skipped. The first twelve skips are reported.

## Encore-4A compatibility

The output includes Encore launcher files, blank favorites lists and a card setup README. You can ignore these when using the library on your computer. To use the library with Encore, copy the contents of the destination to the root of a FAT32 micro flash card, then eject it.

**Launching Extended BASIC programs on Encore requires your own interpreter.** Include the supported Extended BASIC .C and .G pair or provide a compatible XBASIC.SYS. The organizer checks the interpreter hash before building the per-folder loaders. Without it, XB programs are still written, but the Encore browser hides them. Add the interpreter and run again into a fresh destination. TIBASIC.SYS is generated automatically. Classification, program dialect detection and titles inferred from text can be wrong. Verify important entries on hardware.

## Rebuild the fingerprint database

Use a previously organized folder or ZIP as the reference. Run this from the directory containing the executable. The output must be a new file.

```sh
./ti99-organizer -build-catalog "cleaned-card.zip" titles.new.tsv
```

The source needs the main folders at its root. Put cleaned titles under their category, optionally in an alphabetical folder. Keep each disk set together under its own named subfolder. The builder ignores support files and DUMPS. It indexes the loose programs already in BASIC and XBASIC and hashes whole disks separately. It does not infer labels from the previous index or extract extra programs in this mode.

Records contain metadata only. Distinct items with the same name keep their numbered suffixes. For identical fingerprints, the builder reports the duplicates and prefers a disk set, a specific category, then a shorter name. Conflicting BASIC dialects stop the build for review. Review the TSV before sharing it because it contains your collection's title labels.

To update the bundled database, replace `titles.tsv` in the organizer source with the reviewed file, then rebuild the executable. The generated TSV covers the supplied collection only. Use your complete reference library for a full rebuild.

## Building

Build from the repository root with Go 1.25 or newer. The organizer uses only the Go standard library.

```sh
git clone https://github.com/Distortions81/ti99-organizer.git
cd ti99-organizer
go test ./...
go build .
```

## Data and credits

The BASIC tokenizer is adapted from TapeDeck99. The metadata in titles.tsv uses cleaned titles from TapeDeck99, the TI-99 software library, historical catalogs and the organized Encore disk and cartridge collections. Each row contains SHA-256, main folder, category, optional disk group and title, separated by tabs. Disk keys use the image bytes. Cartridge keys use one byte for CPU bank count followed by CPU and GROM data. Program keys use the normalized first and last table addresses as two big-endian words followed by the relocated body. The topic rules in topics.tsv are applied in file order to break ties.

The two `.hex` files contain the Encore launcher routines written for the TI Graphics Programming Language. The Extended BASIC interpreter comes from the user’s own cartridge image.

## License

[MIT](LICENSE). The license covers the organizer. Your own software collection remains subject to its original licenses.
